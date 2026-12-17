package daemon

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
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
	embeddedHubOverrideFile = "embedded-hub.json"
	embeddedHubIDFile       = "embedded-hub-id"
	embeddedHubTokensFile   = "embedded-tokens.json"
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
}

// EmbeddedHubStatus is the secret-free status snapshot returned to CLI and
// Host IPC (hub.embedded_status).
type EmbeddedHubStatus struct {
	Enabled          bool                         `json:"enabled"`
	Running          bool                         `json:"running"`
	ListenAddr       string                       `json:"listen_addr,omitempty"`
	EffectiveAddr    string                       `json:"effective_addr,omitempty"`
	PublicURL        string                       `json:"public_url,omitempty"`
	AuthMode         string                       `json:"auth_mode,omitempty"`
	AcceptPeers      bool                         `json:"accept_peers"`
	Stateless        bool                         `json:"stateless"`
	AllowComputer    bool                         `json:"allow_computer"`
	LocalHubID       string                       `json:"local_hub_id,omitempty"`
	PrincipalID      string                       `json:"principal_id,omitempty"`
	HostID           string                       `json:"host_id,omitempty"`
	ActiveSessions   int                          `json:"active_sessions"`
	ConnectedClients []mcphub.ConnectedClientInfo `json:"connected_clients,omitempty"`
	HasLocalToken    bool                         `json:"has_local_token"`
	LocalTokenID     string                       `json:"local_token_id,omitempty"`
	ActiveTokenCount int                          `json:"active_token_count"`
	Source           string                       `json:"source"`
	LastError        string                       `json:"last_error,omitempty"`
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

	tokens     *mcphub.TokenStore
	peerAuth   *authstore.Store
	peerReg    *mcphub.HostRegistry
	provider   mcphub.ToolProvider
	hubSrv     *mcphub.Server
	httpSrv    *http.Server
	ln         net.Listener
	effectiveA string
	serveDone  chan struct{}
	srvCancel  context.CancelFunc
}

func embeddedHubOverridePath(dataDir string) string {
	return filepath.Join(dataDir, embeddedHubOverrideFile)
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
		eff.PublicURL = strings.TrimSpace(ov.PublicURL)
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

	embeddedAS, externalVerifier, err := buildEmbeddedOAuth(d.cfg.DataDir, cfg, authMode)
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
		})
		extraRoutes = func(mux *http.ServeMux) {
			mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
		}
	}

	hubSrv, err := mcphub.NewServer(mcphub.ServerConfig{
		Version:       d.cfg.Version,
		HubID:         localHubID,
		PublicURL:     cfg.PublicURL,
		Authenticator: auth,
		EmbeddedAS:    embeddedAS,
		Provider:      provider,
		Stateless:     cfg.Stateless,
		ExtraRoutes:   extraRoutes,
		Logger:        d.log,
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
	d.embeddedHub.peerAuth = peerAuth
	d.embeddedHub.peerReg = peerReg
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
	d.embeddedHub.peerAuth = nil
	d.embeddedHub.peerReg = nil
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
	defer d.embeddedHub.mu.Unlock()

	st := EmbeddedHubStatus{
		Enabled:       d.embeddedHub.enabled,
		Running:       d.embeddedHub.httpSrv != nil,
		ListenAddr:    d.embeddedHub.effective.ListenAddr,
		EffectiveAddr: d.embeddedHub.effectiveA,
		PublicURL:     d.embeddedHub.effective.PublicURL,
		AuthMode:      d.embeddedHub.effective.AuthMode,
		AcceptPeers:   d.embeddedHub.effective.AcceptPeers,
		Stateless:     d.embeddedHub.effective.Stateless,
		AllowComputer: d.embeddedHub.effective.AllowComputer,
		LocalHubID:    d.embeddedHub.localHubID,
		HostID:        d.embeddedHub.hostID,
		Source:        d.embeddedHub.source,
		LastError:     d.embeddedHub.lastError,
	}
	if st.LocalHubID != "" {
		st.PrincipalID = "hub:embedded:" + st.LocalHubID
	}
	if d.embeddedHub.hubSrv != nil {
		st.ActiveSessions = d.embeddedHub.hubSrv.ActiveSessions()
		clients := d.embeddedHub.hubSrv.ConnectedClients()
		if d.embeddedHub.tokens != nil && len(clients) > 0 {
			labelByID := make(map[string]string)
			for _, rec := range d.embeddedHub.tokens.ListTokens() {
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
	if d.embeddedHub.tokens != nil {
		if rec, ok := d.embeddedHub.tokens.ActiveLocalToken(); ok {
			st.HasLocalToken = true
			st.LocalTokenID = rec.TokenID
		}
		st.ActiveTokenCount = d.embeddedHub.tokens.ActiveCount()
	}
	return st
}

// ConfigureEmbeddedHub persists an operator override and live-applies it
// (starting, restarting, or stopping the Embedded HTTP MCP Hub without
// restarting codebridged).
func (d *Daemon) ConfigureEmbeddedHub(ctx context.Context, ov EmbeddedHubOverride) (EmbeddedHubStatus, error) {
	if d.embeddedHub == nil {
		return EmbeddedHubStatus{}, errors.New("embedded hub not initialized")
	}
	d.embeddedHub.switchMu.Lock()
	defer d.embeddedHub.switchMu.Unlock()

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
		if _, err := mcphub.ParseAuthMode(ov.AuthMode); err != nil {
			return d.EmbeddedHubStatus(), err
		}
		if _, err := compat.ParseSchemaProfile(ov.SchemaProfile); err != nil {
			return d.EmbeddedHubStatus(), err
		}
	}

	if err := saveEmbeddedHubOverride(d.cfg.DataDir, ov); err != nil {
		return d.EmbeddedHubStatus(), fmt.Errorf("persist embedded hub config: %w", err)
	}

	d.stopEmbeddedHubLocked(ctx)

	d.embeddedHub.mu.Lock()
	next := d.embeddedHub.effective
	next.ListenAddr = strings.TrimSpace(ov.ListenAddr)
	next.PublicURL = strings.TrimSpace(ov.PublicURL)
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

func buildEmbeddedOAuth(dataDir string, cfg EmbeddedHubConfig, mode mcphub.AuthMode) (*authserver.Server, *oauthresource.Verifier, error) {
	if mode != mcphub.AuthModeOAuth && mode != mcphub.AuthModeBoth {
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
			return nil, nil, fmt.Errorf("hash embedded AS admin password: %w", err)
		}
		usersRaw = "admin:" + string(hash)
	}
	if usersRaw != "" {
		users, err := parseASUsers(usersRaw)
		if err != nil {
			return nil, nil, err
		}
		pub := strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
		if !strings.HasPrefix(pub, "https://") {
			return nil, nil, errors.New("embedded OAuth AS requires an https:// -mcp-public-url")
		}
		resource := strings.TrimRight(strings.TrimSpace(cfg.OAuthResource), "/")
		if resource == "" {
			resource = pub + "/mcp"
		}
		as, err := authserver.New(authserver.Config{
			Issuer:    pub,
			Resource:  resource,
			Users:     users,
			KeyPath:   filepath.Join(dataDir, "embedded-as-key.pem"),
			StorePath: filepath.Join(dataDir, "embedded-as-store.json"),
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
