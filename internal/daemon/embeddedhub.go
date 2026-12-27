package daemon

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/edynasty/codebridge/internal/oauthresource"
	"golang.org/x/crypto/bcrypt"
)

const (
	embeddedHubOverrideFile   = "embedded-hub.json"
	embeddedHubIDFile         = "embedded-hub-id"
	embeddedHubTokensFile     = "embedded-tokens.json"
	embeddedHubOAuthUsersFile = "embedded-oauth-users.json"
)

// EmbeddedHubConfig configures the optional in-process universal MCP HTTP Hub
// hosted inside codebridged. Disabled by default (ListenAddr == "").
type EmbeddedHubConfig struct {
	ListenAddr           string
	PublicURL            string
	AuthMode             string
	AcceptPeers          bool
	Stateless            bool
	BehindReverseProxy   bool
	InsecureLAN          bool
	AllowComputer        bool
	SchemaProfile        string
	LocalHostName        string
	LocalHostNote        string
	OAuthIssuer          string
	OAuthJWKSURL         string
	OAuthResource        string
	OAuthScope           string
	OAuthAccountMode     string
	OAuthAllowedSubjects string
	OAuthAccountMap      string
	ASUsers              string
	ASAdminPassword      string
}

// EmbeddedHubOverride is the durable operator override stored at
// <data-dir>/embedded-hub.json (symmetric with tunnel.json; carries zero secrets).
type EmbeddedHubOverride struct {
	Enabled            bool   `json:"enabled"`
	ListenAddr         string `json:"listen_addr,omitempty"`
	PublicURL          string `json:"public_url,omitempty"`
	AuthMode           string `json:"auth_mode,omitempty"`
	AcceptPeers        bool   `json:"accept_peers,omitempty"`
	Stateless          bool   `json:"stateless,omitempty"`
	BehindReverseProxy bool   `json:"behind_reverse_proxy,omitempty"`
	InsecureLAN        bool   `json:"insecure_lan,omitempty"`
	AllowComputer      bool   `json:"allow_computer,omitempty"`
	SchemaProfile      string `json:"schema_profile,omitempty"`
	LocalHostName      string `json:"local_host_name,omitempty"`
	LocalHostNote      string `json:"local_host_note,omitempty"`
}

// EmbeddedHubConfigureRequest extends EmbeddedHubOverride with transient OAuth
// credential fields accepted by hub.embedded_configure. OAuthPassword is never
// persisted to embedded-hub.json; only its bcrypt hash is stored in a 0600 file
// under <data-dir>/private/.
type EmbeddedHubConfigureRequest struct {
	EmbeddedHubOverride
	OAuthUsername string `json:"oauth_username,omitempty"`
	OAuthPassword string `json:"oauth_password,omitempty"`
}

type embeddedOAuthUserFile struct {
	Username   string `json:"username"`
	BcryptHash string `json:"bcrypt_hash"`
}

// EmbeddedHubStatus is the secret-free status snapshot returned to CLI and
// Host IPC (hub.embedded_status).
type EmbeddedHubStatus struct {
	Enabled            bool                            `json:"enabled"`
	Running            bool                            `json:"running"`
	ListenAddr         string                          `json:"listen_addr,omitempty"`
	EffectiveAddr      string                          `json:"effective_addr,omitempty"`
	PublicURL          string                          `json:"public_url,omitempty"`
	AuthMode           string                          `json:"auth_mode,omitempty"`
	AcceptPeers        bool                            `json:"accept_peers"`
	Stateless          bool                            `json:"stateless"`
	BehindReverseProxy bool                            `json:"behind_reverse_proxy"`
	InsecureLAN        bool                            `json:"insecure_lan"`
	AllowComputer      bool                            `json:"allow_computer"`
	SchemaProfile      string                          `json:"schema_profile,omitempty"`
	LocalHubID         string                          `json:"local_hub_id,omitempty"`
	PrincipalID        string                          `json:"principal_id,omitempty"`
	HostID             string                          `json:"host_id,omitempty"`
	ActiveSessions     int                             `json:"active_sessions"`
	ConnectedClients   []mcphub.ConnectedClientInfo    `json:"connected_clients,omitempty"`
	LocalHost          *mcphub.HostInfo                `json:"local_host,omitempty"`
	Peers              []mcphub.HostInfo               `json:"peers,omitempty"`
	HasLocalToken      bool                            `json:"has_local_token"`
	LocalTokenID       string                          `json:"local_token_id,omitempty"`
	HasRemoteToken     bool                            `json:"has_remote_token"`
	RemoteTokenCount   int                             `json:"remote_token_count"`
	ActiveTokenCount   int                             `json:"active_token_count"`
	OAuthEnabled       bool                            `json:"oauth_enabled"`
	OAuthIssuer        string                          `json:"oauth_issuer,omitempty"`
	OAuthUsername      string                          `json:"oauth_username,omitempty"`
	OAuthHasPassword   bool                            `json:"oauth_has_password"`
	OAuthClients       []authserver.PublicClientRecord `json:"oauth_clients,omitempty"`
	Source             string                          `json:"source"`
	LastError          string                          `json:"last_error,omitempty"`
}

type embeddedHubRuntime struct {
	mu       sync.Mutex
	switchMu sync.Mutex

	effective  EmbeddedHubConfig
	enabled    bool
	source     string
	localHubID string
	hostID     string
	lastError  string

	tokens           *mcphub.TokenStore
	embeddedAS       *authserver.Server
	hasExternalOAuth bool
	peerAuth         *authstore.Store
	peerReg          *mcphub.HostRegistry
	localProv        *mcphub.LocalProvider
	provider         mcphub.ToolProvider
	hubSrv           *mcphub.Server
	httpSrv          *http.Server
	ln               net.Listener
	effectiveA       string
	serveDone        chan struct{}
	srvCancel        context.CancelFunc
}

func embeddedHubOverridePath(dataDir string) string {
	return filepath.Join(dataDir, embeddedHubOverrideFile)
}

func embeddedOAuthUsersPath(dataDir string) string {
	return filepath.Join(dataDir, "private", embeddedHubOAuthUsersFile)
}

func normalizeOAuthUsername(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "admin", nil
	}
	if len(u) > 64 || strings.ContainsAny(u, ":, \t\r\n\x00") {
		return "", errors.New("oauth_username must be 1-64 characters without spaces or ':'")
	}
	return u, nil
}

func loadEmbeddedOAuthUser(dataDir string) (embeddedOAuthUserFile, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return embeddedOAuthUserFile{}, false, nil
	}
	b, err := os.ReadFile(embeddedOAuthUsersPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return embeddedOAuthUserFile{}, false, nil
	}
	if err != nil {
		return embeddedOAuthUserFile{}, false, err
	}
	var rec embeddedOAuthUserFile
	if err := json.Unmarshal(b, &rec); err != nil {
		return embeddedOAuthUserFile{}, false, err
	}
	rec.Username = strings.TrimSpace(rec.Username)
	rec.BcryptHash = strings.TrimSpace(rec.BcryptHash)
	if rec.Username == "" || !strings.HasPrefix(rec.BcryptHash, "$2") {
		return embeddedOAuthUserFile{}, false, nil
	}
	return rec, true, nil
}

func writeEmbeddedOAuthUserFile(dataDir string, rec embeddedOAuthUserFile) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New("data_dir is empty")
	}
	privDir := filepath.Join(dataDir, "private")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	path := embeddedOAuthUsersPath(dataDir)
	tmp, err := os.CreateTemp(privDir, ".embedded-oauth-users-*.json")
	if err != nil {
		return err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(staged, path)
}

func saveEmbeddedOAuthUser(dataDir, username, password string) (embeddedOAuthUserFile, error) {
	normUser, err := normalizeOAuthUsername(username)
	if err != nil {
		return embeddedOAuthUserFile{}, err
	}
	if len(strings.TrimSpace(password)) < 4 {
		return embeddedOAuthUserFile{}, errors.New("oauth_password must be at least 4 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return embeddedOAuthUserFile{}, fmt.Errorf("hash oauth password: %w", err)
	}
	rec := embeddedOAuthUserFile{
		Username:   normUser,
		BcryptHash: string(hash),
	}
	if err := writeEmbeddedOAuthUserFile(dataDir, rec); err != nil {
		return embeddedOAuthUserFile{}, err
	}
	return rec, nil
}

// normalizeEmbeddedPublicURL sanitizes operator-supplied PublicURL values:
//   - splits multiline paste mistakes and prefers the first https:// (or http://) line,
//     falling back to the last non-empty line,
//   - auto-prepends https:// when a bare hostname (e.g. "cb.example.com") is entered,
//   - trims trailing slashes and trailing "/mcp" or "/sse" suffixes so issuer/resource URLs stay clean.
func normalizeEmbeddedPublicURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var chosen string
	for _, line := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\r' || r == '\n'
	}) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "https://") || strings.HasPrefix(line, "http://") {
			chosen = line
			break
		}
		chosen = line
	}
	if chosen == "" {
		return ""
	}
	// If someone pasted two URLs separated by spaces on one line, take the first token.
	if fields := strings.Fields(chosen); len(fields) > 0 {
		chosen = fields[0]
	}
	if !strings.Contains(chosen, "://") && !strings.ContainsAny(chosen, " \t") {
		chosen = "https://" + chosen
	}
	chosen = strings.TrimRight(chosen, "/")
	if u, err := url.Parse(chosen); err == nil && u.Host != "" {
		p := strings.TrimRight(u.Path, "/")
		switch p {
		case "/mcp", "/sse":
			u.Path = ""
			chosen = strings.TrimRight(u.String(), "/")
		}
	}
	return chosen
}

func (d *Daemon) effectiveEmbeddedPublicURL() string {
	if d.embeddedHub != nil {
		d.embeddedHub.mu.Lock()
		pub := normalizeEmbeddedPublicURL(d.embeddedHub.effective.PublicURL)
		d.embeddedHub.mu.Unlock()
		if strings.HasPrefix(pub, "https://") {
			return pub
		}
	}
	return d.activeCloudflarePublicURL()
}

func loadEmbeddedHubOverride(dataDir string) (EmbeddedHubOverride, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return EmbeddedHubOverride{}, false, nil
	}
	b, err := os.ReadFile(embeddedHubOverridePath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return EmbeddedHubOverride{}, false, nil
	}
	if err != nil {
		return EmbeddedHubOverride{}, false, err
	}
	var ov EmbeddedHubOverride
	if err := json.Unmarshal(b, &ov); err != nil {
		return EmbeddedHubOverride{}, false, err
	}
	return ov, true, nil
}

func saveEmbeddedHubOverride(dataDir string, ov EmbeddedHubOverride) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(ov, "", "  ")
	if err != nil {
		return err
	}
	path := embeddedHubOverridePath(dataDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadOrCreateEmbeddedHubID(dataDir string) (string, error) {
	if strings.TrimSpace(dataDir) == "" {
		return mintLocalHubID()
	}
	path := filepath.Join(dataDir, embeddedHubIDFile)
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	id, err := mintLocalHubID()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(id+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return id, nil
}

func mintLocalHubID() (string, error) {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "emb_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func (d *Daemon) initEmbeddedHubConfig() {
	eff := d.cfg.EmbeddedHub
	source := "none"
	enabled := strings.TrimSpace(eff.ListenAddr) != ""
	if enabled {
		source = "config"
	}
	if ov, present, err := loadEmbeddedHubOverride(d.cfg.DataDir); err != nil {
		d.log.Warn("embedded hub override ignored", "path", embeddedHubOverridePath(d.cfg.DataDir), "error", err.Error())
	} else if present {
		source = "override"
		enabled = ov.Enabled
		if strings.TrimSpace(ov.ListenAddr) != "" {
			eff.ListenAddr = strings.TrimSpace(ov.ListenAddr)
		} else if enabled && strings.TrimSpace(eff.ListenAddr) == "" {
			eff.ListenAddr = "127.0.0.1:8090"
		}
		eff.PublicURL = normalizeEmbeddedPublicURL(ov.PublicURL)
		if strings.TrimSpace(ov.AuthMode) != "" {
			eff.AuthMode = strings.TrimSpace(ov.AuthMode)
		}
		eff.AcceptPeers = ov.AcceptPeers
		eff.Stateless = ov.Stateless
		eff.BehindReverseProxy = ov.BehindReverseProxy
		eff.InsecureLAN = ov.InsecureLAN
		eff.AllowComputer = ov.AllowComputer
		if strings.TrimSpace(ov.SchemaProfile) != "" {
			eff.SchemaProfile = strings.TrimSpace(ov.SchemaProfile)
		}
		eff.LocalHostName = strings.TrimSpace(ov.LocalHostName)
		eff.LocalHostNote = strings.TrimSpace(ov.LocalHostNote)
	}
	if strings.TrimSpace(eff.AuthMode) == "" {
		eff.AuthMode = string(mcphub.AuthModeBearer)
	}
	if strings.TrimSpace(eff.SchemaProfile) == "" {
		eff.SchemaProfile = string(compat.ProfileUniversal)
	}

	rt := &embeddedHubRuntime{
		effective: eff,
		enabled:   enabled,
		source:    source,
	}
	d.embeddedHub = rt

	// If embedded hub ID already exists on disk (or is enabled now), register it
	// immediately so per-principal permission queries know the embedded hub principal.
	if enabled {
		if id, err := loadOrCreateEmbeddedHubID(d.cfg.DataDir); err == nil {
			rt.localHubID = id
			d.SetLocalHubID(id)
		}
	} else if b, err := os.ReadFile(filepath.Join(d.cfg.DataDir, embeddedHubIDFile)); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			rt.localHubID = id
		}
	}
}

func (d *Daemon) startEmbeddedHub() error {
	if d.embeddedHub == nil {
		return nil
	}
	d.embeddedHub.switchMu.Lock()
	defer d.embeddedHub.switchMu.Unlock()

	d.embeddedHub.mu.Lock()
	enabled := d.embeddedHub.enabled
	cfg := d.embeddedHub.effective
	d.embeddedHub.mu.Unlock()

	if !enabled {
		return nil
	}
	return d.startEmbeddedHubLocked(cfg)
}

func (d *Daemon) startEmbeddedHubLocked(cfg EmbeddedHubConfig) error {
	listenAddr := strings.TrimSpace(cfg.ListenAddr)
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8090"
	}
	if err := mcphub.ValidateListenPolicy(listenAddr, cfg.PublicURL, cfg.BehindReverseProxy, cfg.InsecureLAN, false); err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}
	authMode, err := mcphub.ParseAuthMode(cfg.AuthMode)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}
	profile, err := compat.ParseSchemaProfile(cfg.SchemaProfile)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}

	localHubID, err := loadOrCreateEmbeddedHubID(d.cfg.DataDir)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}
	d.SetLocalHubID(localHubID)

	tokens, err := mcphub.OpenTokenStore(filepath.Join(d.cfg.DataDir, embeddedHubTokensFile), true)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}
	if _, hasLocal := tokens.ActiveLocalToken(); !hasLocal {
		if _, _, err := tokens.CreateToken(mcphub.CreateTokenRequest{
			Label:         "embedded-local",
			AccountID:     authstore.DefaultAccount,
			ScopeChannel:  mcphub.ScopeChannelLocalMCP,
			AllowComputer: cfg.AllowComputer,
		}); err != nil {
			d.setEmbeddedHubErr(err)
			return err
		}
	}

	embeddedAS, externalVerifier, err := buildEmbeddedOAuth(d.cfg.DataDir, cfg, authMode, d.effectiveEmbeddedPublicURL, d.log)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}

	acctMode, err := mcphub.ParseAccountMode(cfg.OAuthAccountMode)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}
	acctMap, err := parseEmbeddedAccountMap(cfg.OAuthAccountMap)
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}

	auth, err := mcphub.NewAuthenticator(mcphub.AuthConfig{
		Mode:               authMode,
		PublicURL:          cfg.PublicURL,
		DynamicPublicURL:   d.effectiveEmbeddedPublicURL,
		EmbeddedMode:       true,
		Tokens:             tokens,
		EmbeddedAS:         embeddedAS,
		ExternalVerifier:   externalVerifier,
		ExternalAuthServer: cfg.OAuthIssuer,
		OAuthResource:      cfg.OAuthResource,
		RequiredScope:      cfg.OAuthScope,
		AccountMode:        acctMode,
		AllowedSubjects:    splitCommaList(cfg.OAuthAllowedSubjects),
		SubjectAccountMap:  acctMap,
		OAuthAllowComputer: cfg.AllowComputer,
	})
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}

	localProv, err := mcphub.NewLocalProvider(mcphub.LocalProviderConfig{
		SocketPath:       d.cfg.MCPSocket,
		EmbeddedHubToken: d.EmbeddedHubToken(),
		CustomHostName:   cfg.LocalHostName,
		HostNote:         cfg.LocalHostNote,
		AccountID:        authstore.DefaultAccount,
		DaemonVersion:    d.cfg.Version,
		SchemaProfile:    profile,
		Logger:           d.log,
	})
	if err != nil {
		d.setEmbeddedHubErr(err)
		return err
	}

	var (
		provider    mcphub.ToolProvider = localProv
		peerAuth    *authstore.Store
		peerReg     *mcphub.HostRegistry
		extraRoutes func(*http.ServeMux)
	)
	if d.embeddedHubProviderHook != nil {
		provider, extraRoutes, err = d.embeddedHubProviderHook(cfg, localHubID, localProv)
		if err != nil {
			_ = localProv.Close()
			d.setEmbeddedHubErr(err)
			return err
		}
	} else if cfg.AcceptPeers {
		pa, err := authstore.Open(filepath.Join(d.cfg.DataDir, "embedded-peers-auth.json"))
		if err != nil {
			_ = localProv.Close()
			d.setEmbeddedHubErr(err)
			return err
		}
		peerAuth = pa
		reg, err := mcphub.NewHostRegistry(mcphub.RegistryConfig{
			HubID:     localHubID,
			HubName:   localProv.HostName() + " (Embedded Hub)",
			AuthStore: peerAuth,
			Logger:    d.log,
		})
		if err != nil {
			_ = localProv.Close()
			d.setEmbeddedHubErr(err)
			return err
		}
		peerReg = reg
		provider = mcphub.NewMultiHostRouter(mcphub.RouterConfig{
			Local:         localProv,
			Registry:      reg,
			SchemaProfile: profile,
			OnRemoteCallComplete: func(_ context.Context, ev mcphub.RemoteCallAuditEvent) {
				d.recordRemoteHubToolCall(localHubID, ev)
			},
		})
		extraRoutes = func(mux *http.ServeMux) {
			mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
		}
	}

	var allowedHosts []string
	if cfg.InsecureLAN || cfg.BehindReverseProxy {
		if listenHost, _, err := net.SplitHostPort(listenAddr); err == nil {
			h := strings.TrimSpace(listenHost)
			if h != "" && h != "0.0.0.0" && h != "::" && h != "127.0.0.1" && h != "localhost" && h != "::1" {
				allowedHosts = append(allowedHosts, h)
			}
		}
	}
	var hookAllowedHosts []string
	hookAllowedHosts = append(hookAllowedHosts, allowedHosts...)
	if strings.TrimSpace(cfg.PublicURL) != "" {
		hookAllowedHosts = append(hookAllowedHosts, cfg.PublicURL)
	}
	hookGuard := mcphub.HostAndOriginGuardWithDynamic(hookAllowedHosts, nil, func() []string {
		var out []string
		if u := strings.TrimSpace(d.effectiveEmbeddedPublicURL()); u != "" {
			out = append(out, u)
		}
		if embeddedAS != nil {
			if iss := strings.TrimSpace(embeddedAS.Issuer()); iss != "" {
				out = append(out, iss)
			}
		}
		return out
	})
	baseExtra := extraRoutes
	combinedExtra := func(mux *http.ServeMux) {
		if baseExtra != nil {
			baseExtra(mux)
		}
		d.registerEmbeddedHookRoutes(mux, auth, hookGuard)
	}

	hubSrv, err := mcphub.NewServer(mcphub.ServerConfig{
		Version:          d.cfg.Version,
		HubID:            localHubID,
		PublicURL:        cfg.PublicURL,
		DynamicPublicURL: d.effectiveEmbeddedPublicURL,
		AllowedHosts:     allowedHosts,
		Authenticator:    auth,
		EmbeddedAS:       embeddedAS,
		Provider:         provider,
		Stateless:        cfg.Stateless,
		EventsMiddleware: d.embeddedHubEventsMiddleware(localHubID),
		ExtraRoutes:      combinedExtra,
		Logger:           d.log,
	})
	if err != nil {
		_ = provider.Close()
		d.setEmbeddedHubErr(err)
		return err
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		_ = hubSrv.Close()
		_ = provider.Close()
		d.setEmbeddedHubErr(err)
		return fmt.Errorf("embedded hub listen %s: %w", listenAddr, err)
	}

	srvCtx, srvCancel := context.WithCancel(context.Background())
	httpSrv := &http.Server{
		Handler:           hubSrv.Handler(),
		BaseContext:       func(net.Listener) context.Context { return srvCtx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			d.log.Error("embedded hub stopped unexpectedly", "error", err.Error())
			d.setEmbeddedHubErr(err)
		}
	}()

	d.embeddedHub.mu.Lock()
	d.embeddedHub.effective = cfg
	d.embeddedHub.effective.ListenAddr = listenAddr
	d.embeddedHub.enabled = true
	d.embeddedHub.localHubID = localHubID
	d.embeddedHub.hostID = localProv.HostID()
	d.embeddedHub.tokens = tokens
	d.embeddedHub.embeddedAS = embeddedAS
	d.embeddedHub.hasExternalOAuth = externalVerifier != nil
	d.embeddedHub.peerAuth = peerAuth
	d.embeddedHub.peerReg = peerReg
	d.embeddedHub.localProv = localProv
	d.embeddedHub.provider = provider
	d.embeddedHub.hubSrv = hubSrv
	d.embeddedHub.httpSrv = httpSrv
	d.embeddedHub.ln = ln
	d.embeddedHub.effectiveA = ln.Addr().String()
	d.embeddedHub.serveDone = serveDone
	d.embeddedHub.srvCancel = srvCancel
	d.embeddedHub.lastError = ""
	d.embeddedHub.mu.Unlock()

	d.log.Info("embedded mcp hub started",
		"listen_addr", ln.Addr().String(),
		"local_hub_id", localHubID,
		"auth_mode", string(authMode),
		"accept_peers", cfg.AcceptPeers,
		"stateless", cfg.Stateless,
	)
	return nil
}

func (d *Daemon) stopEmbeddedHub(ctx context.Context) {
	if d.embeddedHub == nil {
		return
	}
	d.embeddedHub.switchMu.Lock()
	defer d.embeddedHub.switchMu.Unlock()
	d.stopEmbeddedHubLocked(ctx)
}

func (d *Daemon) stopEmbeddedHubLocked(ctx context.Context) {
	d.embeddedHub.mu.Lock()
	httpSrv := d.embeddedHub.httpSrv
	hubSrv := d.embeddedHub.hubSrv
	peerReg := d.embeddedHub.peerReg
	prov := d.embeddedHub.provider
	ln := d.embeddedHub.ln
	done := d.embeddedHub.serveDone
	srvCancel := d.embeddedHub.srvCancel
	d.embeddedHub.httpSrv = nil
	d.embeddedHub.hubSrv = nil
	d.embeddedHub.embeddedAS = nil
	d.embeddedHub.hasExternalOAuth = false
	d.embeddedHub.peerAuth = nil
	d.embeddedHub.peerReg = nil
	d.embeddedHub.localProv = nil
	d.embeddedHub.provider = nil
	d.embeddedHub.ln = nil
	d.embeddedHub.effectiveA = ""
	d.embeddedHub.serveDone = nil
	d.embeddedHub.srvCancel = nil
	d.embeddedHub.mu.Unlock()

	if srvCancel != nil {
		srvCancel()
	}
	if httpSrv != nil {
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		if err := httpSrv.Shutdown(shutCtx); err != nil {
			_ = httpSrv.Close()
		}
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	if hubSrv != nil {
		_ = hubSrv.Close()
	}
	if peerReg != nil {
		_ = peerReg.Close()
	}
	if prov != nil {
		_ = prov.Close()
	}
}

func (d *Daemon) setEmbeddedHubErr(err error) {
	if d.embeddedHub == nil || err == nil {
		return
	}
	d.embeddedHub.mu.Lock()
	d.embeddedHub.lastError = err.Error()
	d.embeddedHub.mu.Unlock()
}

// EmbeddedHubStatus returns the secret-free runtime status of the Embedded MCP Hub.
func (d *Daemon) EmbeddedHubStatus() EmbeddedHubStatus {
	if d.embeddedHub == nil {
		return EmbeddedHubStatus{Source: "none"}
	}
	d.embeddedHub.mu.Lock()
	st := EmbeddedHubStatus{
		Enabled:            d.embeddedHub.enabled,
		Running:            d.embeddedHub.httpSrv != nil,
		ListenAddr:         d.embeddedHub.effective.ListenAddr,
		EffectiveAddr:      d.embeddedHub.effectiveA,
		PublicURL:          d.embeddedHub.effective.PublicURL,
		AuthMode:           d.embeddedHub.effective.AuthMode,
		AcceptPeers:        d.embeddedHub.effective.AcceptPeers,
		Stateless:          d.embeddedHub.effective.Stateless,
		BehindReverseProxy: d.embeddedHub.effective.BehindReverseProxy,
		InsecureLAN:        d.embeddedHub.effective.InsecureLAN,
		AllowComputer:      d.embeddedHub.effective.AllowComputer,
		SchemaProfile:      d.embeddedHub.effective.SchemaProfile,
		LocalHubID:         d.embeddedHub.localHubID,
		HostID:             d.embeddedHub.hostID,
		Source:             d.embeddedHub.source,
		LastError:          d.embeddedHub.lastError,
	}
	hubSrv := d.embeddedHub.hubSrv
	peerReg := d.embeddedHub.peerReg
	localProv := d.embeddedHub.localProv
	tokens := d.embeddedHub.tokens
	embeddedAS := d.embeddedHub.embeddedAS
	hasExternalOAuth := d.embeddedHub.hasExternalOAuth
	d.embeddedHub.mu.Unlock()

	if localProv != nil {
		snap := localProv.HostSnapshot()
		st.LocalHost = &snap
	}
	if peerReg != nil {
		st.Peers = peerReg.ListHosts("")
	}

	if st.LocalHubID != "" {
		st.PrincipalID = "hub:embedded:" + st.LocalHubID
	}
	if hubSrv != nil {
		st.ActiveSessions = hubSrv.ActiveSessions()
		clients := hubSrv.ConnectedClients()
		if tokens != nil && len(clients) > 0 {
			labelByID := make(map[string]string)
			for _, rec := range tokens.ListTokens() {
				labelByID[rec.TokenID] = rec.Label
			}
			for i := range clients {
				if clients[i].TokenID != "" && clients[i].TokenLabel == "" {
					clients[i].TokenLabel = labelByID[clients[i].TokenID]
				}
			}
		}
		st.ConnectedClients = clients
	}
	if tokens != nil {
		if rec, ok := tokens.ActiveLocalToken(); ok {
			st.HasLocalToken = true
			st.LocalTokenID = rec.TokenID
		}
		st.RemoteTokenCount = tokens.ActiveRemoteTokenCount()
		st.HasRemoteToken = st.RemoteTokenCount > 0
		st.ActiveTokenCount = tokens.ActiveCount()
	}
	if u, ok, err := loadEmbeddedOAuthUser(d.cfg.DataDir); err == nil && ok {
		st.OAuthUsername = u.Username
		st.OAuthHasPassword = true
	}
	if st.Running && (embeddedAS != nil || hasExternalOAuth) {
		st.OAuthEnabled = true
	}
	if embeddedAS != nil {
		st.OAuthIssuer = embeddedAS.Issuer()
		st.OAuthClients = embeddedAS.ListClients()
		if !st.OAuthHasPassword {
			if names := embeddedAS.Usernames(); len(names) > 0 {
				st.OAuthUsername = names[0]
				st.OAuthHasPassword = true
			}
		}
	}
	return st
}

// ConfigureEmbeddedHub persists an operator override and live-applies it
// (starting, restarting, or stopping the Embedded HTTP MCP Hub without
// restarting codebridged).
func (d *Daemon) ConfigureEmbeddedHub(ctx context.Context, ov EmbeddedHubOverride) (EmbeddedHubStatus, error) {
	return d.ConfigureEmbeddedHubRequest(ctx, EmbeddedHubConfigureRequest{EmbeddedHubOverride: ov})
}

// ConfigureEmbeddedHubRequest persists non-secret hub config plus optional
// bcrypt-hashed OAuth user credentials (in 0600 private/embedded-oauth-users.json)
// and live-applies the Embedded HTTP MCP Hub configuration.
func (d *Daemon) ConfigureEmbeddedHubRequest(ctx context.Context, req EmbeddedHubConfigureRequest) (EmbeddedHubStatus, error) {
	if d.embeddedHub == nil {
		return EmbeddedHubStatus{}, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.switchMu.Lock()
	defer d.embeddedHub.switchMu.Unlock()

	ov := req.EmbeddedHubOverride
	ov.PublicURL = normalizeEmbeddedPublicURL(ov.PublicURL)
	var authMode mcphub.AuthMode
	if ov.Enabled {
		if strings.TrimSpace(ov.ListenAddr) == "" {
			ov.ListenAddr = "127.0.0.1:8090"
		}
		if strings.TrimSpace(ov.AuthMode) == "" {
			ov.AuthMode = string(mcphub.AuthModeBearer)
		}
		if strings.TrimSpace(ov.SchemaProfile) == "" {
			ov.SchemaProfile = string(compat.ProfileUniversal)
		}
		if err := mcphub.ValidateListenPolicy(ov.ListenAddr, ov.PublicURL, ov.BehindReverseProxy, ov.InsecureLAN, false); err != nil {
			return d.EmbeddedHubStatus(), err
		}
		var err error
		authMode, err = mcphub.ParseAuthMode(ov.AuthMode)
		if err != nil {
			return d.EmbeddedHubStatus(), err
		}
		if _, err := compat.ParseSchemaProfile(ov.SchemaProfile); err != nil {
			return d.EmbeddedHubStatus(), err
		}
	}

	// Handle optional OAuth user credential update (stored only as bcrypt hash in 0600 private file).
	rawPW := req.OAuthPassword
	rawUser := strings.TrimSpace(req.OAuthUsername)
	if rawPW != "" {
		if _, err := saveEmbeddedOAuthUser(d.cfg.DataDir, rawUser, rawPW); err != nil {
			return d.EmbeddedHubStatus(), err
		}
	} else if rawUser != "" {
		if existing, ok, err := loadEmbeddedOAuthUser(d.cfg.DataDir); err == nil && ok && existing.Username != rawUser {
			normUser, normErr := normalizeOAuthUsername(rawUser)
			if normErr != nil {
				return d.EmbeddedHubStatus(), normErr
			}
			existing.Username = normUser
			if err := writeEmbeddedOAuthUserFile(d.cfg.DataDir, existing); err != nil {
				return d.EmbeddedHubStatus(), err
			}
		}
	}

	if ov.Enabled && (authMode == mcphub.AuthModeOAuth || authMode == mcphub.AuthModeBoth) {
		d.embeddedHub.mu.Lock()
		cur := d.embeddedHub.effective
		d.embeddedHub.mu.Unlock()
		hasExternal := strings.TrimSpace(cur.OAuthIssuer) != "" && strings.TrimSpace(cur.OAuthJWKSURL) != ""
		hasCLIUsers := strings.TrimSpace(cur.ASUsers) != "" || strings.TrimSpace(cur.ASAdminPassword) != ""
		_, hasSavedUser, _ := loadEmbeddedOAuthUser(d.cfg.DataDir)
		if !hasExternal && !hasCLIUsers && !hasSavedUser {
			return d.EmbeddedHubStatus(), errors.New("enabling OAuth 2.1 requires setting an OAuth login password (oauth_password)")
		}
	}

	if ov.LocalHostName == "" && ov.LocalHostNote == "" {
		d.embeddedHub.mu.Lock()
		ov.LocalHostName = d.embeddedHub.effective.LocalHostName
		ov.LocalHostNote = d.embeddedHub.effective.LocalHostNote
		d.embeddedHub.mu.Unlock()
	}
	if err := saveEmbeddedHubOverride(d.cfg.DataDir, ov); err != nil {
		return d.EmbeddedHubStatus(), fmt.Errorf("persist embedded hub config: %w", err)
	}

	d.stopEmbeddedHubLocked(ctx)

	d.embeddedHub.mu.Lock()
	next := d.embeddedHub.effective
	next.ListenAddr = strings.TrimSpace(ov.ListenAddr)
	next.PublicURL = normalizeEmbeddedPublicURL(ov.PublicURL)
	if strings.TrimSpace(ov.AuthMode) != "" {
		next.AuthMode = strings.TrimSpace(ov.AuthMode)
	}
	next.AcceptPeers = ov.AcceptPeers
	next.Stateless = ov.Stateless
	next.BehindReverseProxy = ov.BehindReverseProxy
	next.InsecureLAN = ov.InsecureLAN
	next.AllowComputer = ov.AllowComputer
	if strings.TrimSpace(ov.SchemaProfile) != "" {
		next.SchemaProfile = strings.TrimSpace(ov.SchemaProfile)
	}
	next.LocalHostName = strings.TrimSpace(ov.LocalHostName)
	next.LocalHostNote = strings.TrimSpace(ov.LocalHostNote)
	d.embeddedHub.effective = next
	d.embeddedHub.enabled = ov.Enabled
	d.embeddedHub.source = "override"
	d.embeddedHub.lastError = ""
	d.embeddedHub.mu.Unlock()

	if !ov.Enabled {
		d.SetLocalHubID("")
		d.syncCloudflareTunnelWithEmbeddedHub()
		return d.EmbeddedHubStatus(), nil
	}
	if err := d.startEmbeddedHubLocked(next); err != nil {
		d.syncCloudflareTunnelWithEmbeddedHub()
		return d.EmbeddedHubStatus(), err
	}
	d.syncCloudflareTunnelWithEmbeddedHub()
	return d.EmbeddedHubStatus(), nil
}

// CreateEmbeddedOAuthClient creates a static confidential OAuth 2.1 client
// (client_id + one-time client_secret) on the running Embedded AS.
func (d *Daemon) CreateEmbeddedOAuthClient(name, note string, redirectURIs []string) (authserver.PublicClientRecord, string, error) {
	if d.embeddedHub == nil {
		return authserver.PublicClientRecord{}, "", errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	as := d.embeddedHub.embeddedAS
	d.embeddedHub.mu.Unlock()
	if as == nil {
		return authserver.PublicClientRecord{}, "", errors.New("embedded OAuth 2.1 server is not enabled; enable OAuth 2.1 first")
	}
	return as.CreateStaticClientWithNote(name, note, redirectURIs)
}

// UpdateEmbeddedOAuthClient updates the display name and/or account note of a
// registered static or DCR OAuth 2.1 client on the running Embedded AS.
func (d *Daemon) UpdateEmbeddedOAuthClient(clientID string, name *string, note *string) (authserver.PublicClientRecord, error) {
	if d.embeddedHub == nil {
		return authserver.PublicClientRecord{}, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	as := d.embeddedHub.embeddedAS
	d.embeddedHub.mu.Unlock()
	if as == nil {
		return authserver.PublicClientRecord{}, errors.New("embedded OAuth 2.1 server is not enabled")
	}
	return as.UpdateClient(clientID, name, note)
}

// DeleteEmbeddedOAuthClient revokes and removes a static or DCR OAuth 2.1 client
// and immediately evicts any live/cached MCP sessions belonging to it.
func (d *Daemon) DeleteEmbeddedOAuthClient(clientID string) (bool, error) {
	if d.embeddedHub == nil {
		return false, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	as := d.embeddedHub.embeddedAS
	hubSrv := d.embeddedHub.hubSrv
	d.embeddedHub.mu.Unlock()
	if as == nil {
		return false, errors.New("embedded OAuth 2.1 server is not enabled")
	}
	deleted := as.DeleteClient(clientID)
	if deleted && hubSrv != nil {
		hubSrv.EvictOAuthClient(clientID)
	}
	return deleted, nil
}

// RotateEmbeddedLocalToken revokes previous local_mcp tokens and mints a fresh
// cbk_... token for local HTTP MCP access. The plaintext is returned once.
func (d *Daemon) RotateEmbeddedLocalToken(allowComputer *bool) (string, mcphub.PublicTokenRecord, error) {
	tokens, defaultAllow, err := d.ensureEmbeddedTokenStore()
	if err != nil {
		return "", mcphub.PublicTokenRecord{}, err
	}
	allow := defaultAllow
	if allowComputer != nil {
		allow = *allowComputer
	}
	return tokens.RotateLocalToken("embedded-local", authstore.DefaultAccount, allow)
}

// CreateEmbeddedToken creates a revocable Bearer token in the Embedded Hub store.
func (d *Daemon) CreateEmbeddedToken(req mcphub.CreateTokenRequest) (string, mcphub.PublicTokenRecord, error) {
	tokens, _, err := d.ensureEmbeddedTokenStore()
	if err != nil {
		return "", mcphub.PublicTokenRecord{}, err
	}
	return tokens.CreateToken(req)
}

// CreateEmbeddedPeerEnrollment mints a one-time enrollment code so another PC's
// codebridged can attach to this daemon's Embedded Hub (requires AcceptPeers).
func (d *Daemon) CreateEmbeddedPeerEnrollment(ttl time.Duration, accountID string) (string, time.Time, error) {
	if d.embeddedHub == nil {
		return "", time.Time{}, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	pa := d.embeddedHub.peerAuth
	acceptPeers := d.embeddedHub.effective.AcceptPeers
	d.embeddedHub.mu.Unlock()
	if !acceptPeers || pa == nil {
		return "", time.Time{}, errors.New("embedded hub peer mode is not enabled")
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if strings.TrimSpace(accountID) == "" {
		accountID = authstore.DefaultAccount
	}
	return pa.CreateEnrollment(ttl, accountID)
}

// RevokeEmbeddedPeer revokes a paired peer PC from this daemon's Embedded Hub
// and immediately disconnects its active reverse WebSocket session.
func (d *Daemon) RevokeEmbeddedPeer(hostID string) error {
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return errors.New("host_id is required")
	}
	if d.embeddedHub == nil {
		return errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	peerReg := d.embeddedHub.peerReg
	acceptPeers := d.embeddedHub.effective.AcceptPeers
	d.embeddedHub.mu.Unlock()
	if !acceptPeers || peerReg == nil {
		return errors.New("embedded hub peer mode is not enabled")
	}
	return peerReg.RevokeHost(hostID)
}

func (d *Daemon) localHostID() string {
	if d.embeddedHub != nil {
		d.embeddedHub.mu.Lock()
		id := strings.TrimSpace(d.embeddedHub.hostID)
		d.embeddedHub.mu.Unlock()
		if id != "" {
			return id
		}
	}
	if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
		return mcphub.NormalizeHostID(hn)
	}
	return "host-local"
}

func clampHostMetaRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// UpdateEmbeddedHostMeta updates operator-assigned custom display name and
// remark for either this daemon's local Embedded Hub host (applied live without
// restarting the Hub or disconnecting peers) or a paired peer PC.
func (d *Daemon) UpdateEmbeddedHostMeta(hostID, customName, note string) (mcphub.HostInfo, error) {
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return mcphub.HostInfo{}, errors.New("host_id is required")
	}
	customName = clampHostMetaRunes(strings.TrimSpace(customName), 80)
	note = clampHostMetaRunes(strings.TrimSpace(note), 200)
	if d.embeddedHub == nil {
		return mcphub.HostInfo{}, errors.New("embedded hub not initialized")
	}

	d.embeddedHub.mu.Lock()
	localProv := d.embeddedHub.localProv
	peerReg := d.embeddedHub.peerReg
	acceptPeers := d.embeddedHub.effective.AcceptPeers
	localID := strings.TrimSpace(d.embeddedHub.hostID)
	d.embeddedHub.mu.Unlock()

	if localProv != nil && strings.EqualFold(hostID, localID) {
		localProv.UpdateMeta(customName, note)
		d.embeddedHub.mu.Lock()
		d.embeddedHub.effective.LocalHostName = customName
		d.embeddedHub.effective.LocalHostNote = note
		eff := d.embeddedHub.effective
		enabled := d.embeddedHub.enabled
		d.embeddedHub.mu.Unlock()

		ov, present, _ := loadEmbeddedHubOverride(d.cfg.DataDir)
		if !present {
			ov = EmbeddedHubOverride{
				Enabled:            enabled,
				ListenAddr:         eff.ListenAddr,
				PublicURL:          eff.PublicURL,
				AuthMode:           eff.AuthMode,
				AcceptPeers:        eff.AcceptPeers,
				Stateless:          eff.Stateless,
				BehindReverseProxy: eff.BehindReverseProxy,
				InsecureLAN:        eff.InsecureLAN,
				AllowComputer:      eff.AllowComputer,
				SchemaProfile:      eff.SchemaProfile,
			}
		}
		ov.LocalHostName = customName
		ov.LocalHostNote = note
		if err := saveEmbeddedHubOverride(d.cfg.DataDir, ov); err != nil {
			return mcphub.HostInfo{}, fmt.Errorf("persist local host metadata: %w", err)
		}
		return localProv.HostSnapshot(), nil
	}

	if !acceptPeers || peerReg == nil {
		return mcphub.HostInfo{}, errors.New("embedded hub peer mode is not enabled")
	}
	return peerReg.UpdateHostMeta(hostID, customName, note)
}

func (d *Daemon) ensureEmbeddedTokenStore() (*mcphub.TokenStore, bool, error) {
	if d.embeddedHub == nil {
		return nil, false, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.mu.Lock()
	defer d.embeddedHub.mu.Unlock()
	if d.embeddedHub.tokens == nil {
		tokens, err := mcphub.OpenTokenStore(filepath.Join(d.cfg.DataDir, embeddedHubTokensFile), true)
		if err != nil {
			return nil, false, err
		}
		d.embeddedHub.tokens = tokens
	}
	return d.embeddedHub.tokens, d.embeddedHub.effective.AllowComputer, nil
}

func buildEmbeddedOAuth(dataDir string, cfg EmbeddedHubConfig, mode mcphub.AuthMode, dynamicPublicURL func() string, logger *slog.Logger) (*authserver.Server, *oauthresource.Verifier, error) {
	if mode != mcphub.AuthModeOAuth && mode != mcphub.AuthModeBoth {
		return nil, nil, nil
	}
	var (
		embeddedAS *authserver.Server
		verifier   *oauthresource.Verifier
	)

	var users map[string]string
	usersRaw := strings.TrimSpace(cfg.ASUsers)
	adminPW := strings.TrimSpace(cfg.ASAdminPassword)
	if usersRaw != "" {
		parsed, err := parseASUsers(usersRaw)
		if err != nil {
			return nil, nil, err
		}
		users = parsed
	} else if adminPW != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(adminPW), bcrypt.DefaultCost)
		if err != nil {
			return nil, nil, fmt.Errorf("hash embedded AS admin password: %w", err)
		}
		users = map[string]string{"admin": string(hash)}
	} else if saved, ok, err := loadEmbeddedOAuthUser(dataDir); err != nil {
		return nil, nil, fmt.Errorf("read embedded oauth users: %w", err)
	} else if ok {
		users = map[string]string{saved.Username: saved.BcryptHash}
	}

	if len(users) > 0 {
		pub := normalizeEmbeddedPublicURL(cfg.PublicURL)
		if pub != "" && !strings.HasPrefix(pub, "https://") {
			return nil, nil, errors.New("embedded OAuth AS requires an https:// public URL")
		}
		if pub == "" && dynamicPublicURL == nil {
			return nil, nil, errors.New("embedded OAuth AS requires an https:// -mcp-public-url")
		}
		resource := strings.TrimRight(strings.TrimSpace(cfg.OAuthResource), "/")
		if resource == "" && pub != "" {
			resource = pub + "/mcp"
		}
		as, err := authserver.New(authserver.Config{
			Issuer:     pub,
			IssuerFunc: dynamicPublicURL,
			Resource:   resource,
			Users:      users,
			KeyPath:    filepath.Join(dataDir, "embedded-as-key.pem"),
			StorePath:  filepath.Join(dataDir, "embedded-as-store.json"),
			Logger:     logger,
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
			AllowedSubjects: splitCommaList(cfg.OAuthAllowedSubjects),
		})
		if err != nil {
			return nil, nil, err
		}
		verifier = v
	}
	return embeddedAS, verifier, nil
}

func parseASUsers(raw string) (map[string]string, error) {
	users := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, errors.New("CODEBRIDGE_AS_USERS entries must be user:bcryptHash")
		}
		users[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	if len(users) == 0 {
		return nil, errors.New("CODEBRIDGE_AS_USERS is empty")
	}
	return users, nil
}

func parseEmbeddedAccountMap(raw string) (map[string]string, error) {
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
			return nil, fmt.Errorf("invalid account map entry %q (expected subject=account)", entry)
		}
		out[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return out, nil
}

func splitCommaList(raw string) []string {
	var out []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
