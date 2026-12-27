// Package authserver implements a small embedded OAuth 2.1 authorization
// server for the MCP authorization profile: authorization-code + PKCE (S256),
// refresh tokens, RS256 JWT access tokens with a self-published JWKS,
// Client ID Metadata Document (CIMD) clients, and RFC 7591 dynamic client
// registration as the fallback. It exists so a personal CodeBridge manager
// can serve ChatGPT's connector flow without an external identity provider.
package authserver

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	accessTokenTTL   = time.Hour
	refreshTokenTTL  = 30 * 24 * time.Hour
	authCodeTTL      = 5 * time.Minute
	sessionTTL       = 24 * time.Hour
	cimdFetchTimeout = 10 * time.Second
)

// Config wires the embedded AS.
type Config struct {
	// Issuer is the public base URL of the manager, e.g. https://cb.example.com.
	// Optional when IssuerFunc is provided for dynamic HTTPS endpoints (e.g.
	// Cloudflare Quick Tunnel).
	Issuer string
	// IssuerFunc dynamically resolves the current https:// public base URL when
	// Issuer is empty.
	IssuerFunc func() string
	// Resource is the RFC 8707 audience minted into access tokens; defaults
	// to the current issuer when empty.
	Resource string
	// Users maps login names to bcrypt password hashes,
	// "alice:$2a$10$...,bob:$2a$10$...".
	Users map[string]string
	// KeyPath persists the RSA signing key (PEM). Created on first boot.
	KeyPath string
	// StorePath persists registered clients and refresh tokens.
	StorePath string
	// ScopesSupported lists OAuth scopes advertised in metadata. Defaults to
	// ["codebridge.mcp", "codebridge.read"] when empty.
	ScopesSupported []string
	// BrandName is shown on the authorization login page (default "CodeBridge").
	BrandName string
	// Logger receives redacted structured logs for OAuth /token events.
	// Defaults to slog.Default() when nil.
	Logger *slog.Logger
}

// PublicClientRecord is a secret-free summary of a registered OAuth client
// (either operator-created static confidential client or RFC 7591 DCR client).
type PublicClientRecord struct {
	ClientID     string    `json:"client_id"`
	Name         string    `json:"name"`
	Note         string    `json:"note,omitempty"`
	Kind         string    `json:"kind"` // "static" or "dcr"
	RedirectURIs []string  `json:"redirect_uris"`
	HasSecret    bool      `json:"has_secret"`
	Authorized   bool      `json:"authorized,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type Server struct {
	cfg  Config
	keys *rsa.PrivateKey
	kid  string
	log  *slog.Logger

	persistMu sync.Mutex

	mu            sync.Mutex
	users         map[string]string
	codes         map[string]authCode // code -> pending grant
	sessions      map[string]session  // session id -> login
	refresh       map[string]refreshGrant
	dcrClients    map[string]dcrClient    // client_id -> DCR metadata
	staticClients map[string]staticClient // client_id -> static confidential client

	now func() time.Time
}

type authCode struct {
	ClientID      string
	RedirectURI   string
	Resource      string
	Scopes        []string
	Subject       string
	CodeChallenge string
	ExpiresAt     time.Time
}

type session struct {
	Subject   string
	ExpiresAt time.Time
}

type refreshGrant struct {
	ClientID  string
	Resource  string
	Scopes    []string
	Subject   string
	ExpiresAt time.Time
}

type dcrClient struct {
	ID           string
	Name         string `json:"Name,omitempty"`
	Note         string `json:"Note,omitempty"`
	SecretHash   string `json:"SecretHash,omitempty"`
	AuthMethod   string `json:"AuthMethod,omitempty"`
	RedirectURIs []string
	CreatedAt    time.Time
}

type staticClient struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Note         string    `json:"note,omitempty"`
	SecretHash   string    `json:"secret_hash"`
	RedirectURIs []string  `json:"redirect_uris"`
	CreatedAt    time.Time `json:"created_at"`
}

// persisted holds everything that must survive restarts.
type persisted struct {
	DCRClients    map[string]dcrClient    `json:"dcr_clients"`
	StaticClients map[string]staticClient `json:"static_clients,omitempty"`
	Refresh       map[string]refreshGrant `json:"refresh"`
}

// New builds the server, generating and persisting the signing key on first
// boot. Users with invalid bcrypt hashes are rejected at startup.
func New(cfg Config) (*Server, error) {
	cfg.Issuer = strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	cfg.Resource = strings.TrimRight(strings.TrimSpace(cfg.Resource), "/")
	if cfg.Issuer != "" {
		if !strings.HasPrefix(cfg.Issuer, "https://") {
			return nil, errors.New("issuer must be an https URL")
		}
	} else if cfg.IssuerFunc == nil {
		return nil, errors.New("issuer must be an https URL")
	}
	if len(cfg.Users) == 0 {
		return nil, errors.New("CODEBRIDGE_AS_USERS is required (user:bcryptHash,...)")
	}
	usersCopy := make(map[string]string, len(cfg.Users))
	for k, v := range cfg.Users {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			usersCopy[k] = v
		}
	}
	if len(usersCopy) == 0 {
		return nil, errors.New("CODEBRIDGE_AS_USERS is required (user:bcryptHash,...)")
	}
	cfg.ScopesSupported = normalizeScopes(cfg.ScopesSupported)
	if strings.TrimSpace(cfg.BrandName) == "" {
		cfg.BrandName = "CodeBridge"
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		cfg:           cfg,
		log:           logger,
		users:         usersCopy,
		codes:         map[string]authCode{},
		sessions:      map[string]session{},
		refresh:       map[string]refreshGrant{},
		dcrClients:    map[string]dcrClient{},
		staticClients: map[string]staticClient{},
		now:           time.Now,
	}
	if err := s.loadKey(); err != nil {
		return nil, err
	}
	if err := s.loadStore(); err != nil {
		return nil, err
	}
	return s, nil
}

// Kid returns the signing key identifier advertised in JWKS and JWT headers.
func (s *Server) Kid() string { return s.kid }

func (s *Server) logger() *slog.Logger {
	if s != nil && s.log != nil {
		return s.log
	}
	return slog.Default()
}

// Issuer returns the normalized active https:// public issuer URL (empty if dynamic issuer is not yet ready).
func (s *Server) Issuer() string { return s.currentIssuer() }

func (s *Server) currentIssuer() string {
	if s.cfg.Issuer != "" {
		return s.cfg.Issuer
	}
	if s.cfg.IssuerFunc != nil {
		raw := strings.TrimRight(strings.TrimSpace(s.cfg.IssuerFunc()), "/")
		if strings.HasPrefix(raw, "https://") {
			return raw
		}
	}
	return ""
}

func (s *Server) currentResource() string {
	if s.cfg.Resource != "" {
		return s.cfg.Resource
	}
	return s.currentIssuer()
}

// ScopesSupported returns a copy of the configured OAuth scopes.
func (s *Server) ScopesSupported() []string {
	out := make([]string, len(s.cfg.ScopesSupported))
	copy(out, s.cfg.ScopesSupported)
	return out
}

// Usernames returns the sorted list of configured login subjects (never hashes).
func (s *Server) Usernames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.users))
	for name := range s.users {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// UpdateUsers replaces the allowed login username->bcryptHash map and revokes
// existing browser login sessions so password changes take effect immediately.
func (s *Server) UpdateUsers(users map[string]string) error {
	next := make(map[string]string, len(users))
	for k, v := range users {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			next[k] = v
		}
	}
	if len(next) == 0 {
		return errors.New("at least one OAuth user is required")
	}
	s.mu.Lock()
	s.users = next
	s.sessions = map[string]session{}
	s.mu.Unlock()
	return nil
}

// CreateStaticClient generates a confidential OAuth 2.1 client (client_id +
// one-time client_secret) bound to redirectURIs, suitable for connectors such
// as Google Gemini Web that accept a manual Client ID, Client Secret, and
// Redirect URI. Only the SHA-256 hash of client_secret is persisted on disk.
func (s *Server) CreateStaticClient(name string, redirectURIs []string) (PublicClientRecord, string, error) {
	return s.CreateStaticClientWithNote(name, "", redirectURIs)
}

// CreateStaticClientWithNote creates a static confidential OAuth 2.1 client
// with an optional operator account note to distinguish multiple accounts of
// the same AI app (for example, work vs personal Gemini Web accounts).
func (s *Server) CreateStaticClientWithNote(name, note string, redirectURIs []string) (PublicClientRecord, string, error) {
	cleanURIs, err := validateRedirectURIs(redirectURIs)
	if err != nil {
		return PublicClientRecord{}, "", err
	}
	name = sanitizeClientLabel(name, 80)
	if name == "" {
		name = "OAuth Client"
	}
	note = sanitizeClientLabel(note, 80)
	clientID := "cb-client-" + randomToken(12)
	clientSecret := "cbs_" + randomToken(24)
	now := s.now().UTC()
	rec := staticClient{
		ID:           clientID,
		Name:         name,
		Note:         note,
		SecretHash:   hashClientSecret(clientSecret),
		RedirectURIs: cleanURIs,
		CreatedAt:    now,
	}
	s.mu.Lock()
	s.staticClients[clientID] = rec
	s.mu.Unlock()
	s.persist()
	return PublicClientRecord{
		ClientID:     rec.ID,
		Name:         rec.Name,
		Note:         rec.Note,
		Kind:         "static",
		RedirectURIs: append([]string(nil), rec.RedirectURIs...),
		HasSecret:    true,
		CreatedAt:    rec.CreatedAt,
	}, clientSecret, nil
}

// UpdateClient updates the operator-visible display name and/or account note
// for an existing static or DCR OAuth 2.1 client. Passing a non-nil empty note
// clears the note; passing nil leaves that field unchanged.
func (s *Server) UpdateClient(clientID string, name *string, note *string) (PublicClientRecord, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return PublicClientRecord{}, errors.New("client_id is required")
	}
	now := s.now().UTC()
	s.mu.Lock()
	authorized := false
	for _, grant := range s.refresh {
		if grant.ClientID == clientID && grant.ExpiresAt.After(now) {
			authorized = true
			break
		}
	}
	if sc, ok := s.staticClients[clientID]; ok {
		if name != nil {
			if clean := sanitizeClientLabel(*name, 80); clean != "" {
				sc.Name = clean
			}
		}
		if note != nil {
			sc.Note = sanitizeClientLabel(*note, 80)
		}
		s.staticClients[clientID] = sc
		out := PublicClientRecord{
			ClientID:     sc.ID,
			Name:         sc.Name,
			Note:         sc.Note,
			Kind:         "static",
			RedirectURIs: append([]string(nil), sc.RedirectURIs...),
			HasSecret:    sc.SecretHash != "",
			Authorized:   authorized,
			CreatedAt:    sc.CreatedAt,
		}
		s.mu.Unlock()
		s.persist()
		return out, nil
	}
	if dc, ok := s.dcrClients[clientID]; ok {
		if name != nil {
			if clean := sanitizeClientLabel(*name, 80); clean != "" {
				dc.Name = clean
			}
		}
		if note != nil {
			dc.Note = sanitizeClientLabel(*note, 80)
		}
		s.dcrClients[clientID] = dc
		displayName := strings.TrimSpace(dc.Name)
		if displayName == "" {
			displayName = "DCR Client"
		}
		out := PublicClientRecord{
			ClientID:     dc.ID,
			Name:         displayName,
			Note:         dc.Note,
			Kind:         "dcr",
			RedirectURIs: append([]string(nil), dc.RedirectURIs...),
			HasSecret:    dc.SecretHash != "",
			Authorized:   authorized,
			CreatedAt:    dc.CreatedAt,
		}
		s.mu.Unlock()
		s.persist()
		return out, nil
	}
	s.mu.Unlock()
	return PublicClientRecord{}, errors.New("oauth client not found")
}

// ListClients returns secret-free metadata for all static and DCR OAuth clients
// sorted newest-first.
func (s *Server) ListClients() []PublicClientRecord {
	now := s.now().UTC()
	s.mu.Lock()
	authorizedIDs := make(map[string]bool, len(s.refresh))
	for _, grant := range s.refresh {
		if grant.ClientID != "" && grant.ExpiresAt.After(now) {
			authorizedIDs[grant.ClientID] = true
		}
	}
	out := make([]PublicClientRecord, 0, len(s.staticClients)+len(s.dcrClients))
	for _, sc := range s.staticClients {
		out = append(out, PublicClientRecord{
			ClientID:     sc.ID,
			Name:         sc.Name,
			Note:         sc.Note,
			Kind:         "static",
			RedirectURIs: append([]string(nil), sc.RedirectURIs...),
			HasSecret:    sc.SecretHash != "",
			Authorized:   authorizedIDs[sc.ID],
			CreatedAt:    sc.CreatedAt,
		})
	}
	for _, dc := range s.dcrClients {
		name := strings.TrimSpace(dc.Name)
		if name == "" {
			name = "DCR Client"
		}
		out = append(out, PublicClientRecord{
			ClientID:     dc.ID,
			Name:         name,
			Note:         dc.Note,
			Kind:         "dcr",
			RedirectURIs: append([]string(nil), dc.RedirectURIs...),
			HasSecret:    dc.SecretHash != "",
			Authorized:   authorizedIDs[dc.ID],
			CreatedAt:    dc.CreatedAt,
		})
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ClientID < out[j].ClientID
	})
	return out
}

// ClientDisplayName returns the human-readable client name registered for
// clientID (checking static confidential clients, RFC 7591 DCR clients, and
// builtin CIMD metadata), appending the operator account note when present.
// Returns "" if clientID is unknown or unnamed.
func (s *Server) ClientDisplayName(clientID string) string {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return ""
	}
	s.mu.Lock()
	if sc, ok := s.staticClients[clientID]; ok {
		name := formatClientDisplayName(sc.Name, sc.Note)
		s.mu.Unlock()
		return name
	}
	if dc, ok := s.dcrClients[clientID]; ok {
		name := formatClientDisplayName(dc.Name, dc.Note)
		s.mu.Unlock()
		return name
	}
	s.mu.Unlock()
	if doc, ok := builtinCIMD[clientID]; ok {
		return strings.TrimSpace(doc.ClientName)
	}
	return ""
}

func sanitizeClientLabel(raw string, maxRunes int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(clean)
	if len(runes) > maxRunes {
		clean = strings.TrimSpace(string(runes[:maxRunes]))
	}
	return clean
}

func formatClientDisplayName(name, note string) string {
	name = sanitizeClientLabel(name, 80)
	note = sanitizeClientLabel(note, 80)
	if name == "" {
		return note
	}
	if note == "" {
		return name
	}
	if strings.Contains(strings.ToLower(name), strings.ToLower(note)) {
		return name
	}
	return name + " · " + note
}

// IsClientActive reports whether clientID is still an active OAuth client
// (CIMD https:// URL client, or currently registered static / DCR client).
// Returns false after DeleteClient revokes a static or DCR client.
func (s *Server) IsClientActive(clientID string) bool {
	if s == nil {
		return false
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return false
	}
	if strings.HasPrefix(clientID, "https://") {
		return true
	}
	s.mu.Lock()
	_, okStatic := s.staticClients[clientID]
	_, okDCR := s.dcrClients[clientID]
	s.mu.Unlock()
	return okStatic || okDCR
}

// DeleteClient deletes a static or DCR OAuth client and revokes any pending
// authorization codes and refresh tokens issued to it.
func (s *Server) DeleteClient(clientID string) bool {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return false
	}
	s.mu.Lock()
	deleted := false
	if _, ok := s.staticClients[clientID]; ok {
		delete(s.staticClients, clientID)
		deleted = true
	}
	if _, ok := s.dcrClients[clientID]; ok {
		delete(s.dcrClients, clientID)
		deleted = true
	}
	if deleted {
		for code, grant := range s.codes {
			if grant.ClientID == clientID {
				delete(s.codes, code)
			}
		}
		for tok, grant := range s.refresh {
			if grant.ClientID == clientID {
				delete(s.refresh, tok)
			}
		}
	}
	s.mu.Unlock()
	if deleted {
		s.persist()
	}
	return deleted
}

func normalizeScopes(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{"codebridge.mcp", "codebridge.read"}
	}
	return out
}

// ── HTTP handlers ─────────────────────────────────────────────────────────

// Metadata serves /.well-known/oauth-authorization-server (and OpenID Connect
// discovery aliases). Clients read this to discover endpoints, PKCE, and DCR.
func (s *Server) Metadata() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setDiscoveryCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		issuer := s.currentIssuer()
		if issuer == "" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":             "temporarily_unavailable",
				"error_description": "OAuth issuer URL is not ready; configure an HTTPS Public URL or start Cloudflare Tunnel",
			})
			return
		}
		writeJSON(w, map[string]any{
			"issuer":                                         issuer,
			"authorization_endpoint":                         issuer + "/authorize",
			"token_endpoint":                                 issuer + "/token",
			"registration_endpoint":                          issuer + "/register",
			"jwks_uri":                                       issuer + "/jwks.json",
			"response_types_supported":                       []string{"code"},
			"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":               []string{"S256"},
			"token_endpoint_auth_methods_supported":          []string{"none", "client_secret_basic", "client_secret_post"},
			"client_id_metadata_document_supported":          true,
			"authorization_response_iss_parameter_supported": true,
			"scopes_supported":                               s.ScopesSupported(),
		})
	}
}

func setDiscoveryCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
}

// Authorize implements the authorization endpoint: login form (GET) and
// code issuance (POST) with consent folded into the login step — this is a
// personal deployment with operator-defined users, so a separate consent
// screen would be ceremony.
func (s *Server) Authorize() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.currentIssuer() == "" {
			http.Error(w, "OAuth issuer URL is not ready; configure an HTTPS Public URL or start Cloudflare Tunnel", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost {
			s.authorizePost(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if _, err := s.validateAuthorizeRequest(r.Form); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Already logged in? Short-circuit straight to code issuance.
		if subj := s.sessionSubject(r); subj != "" {
			s.issueCode(w, r, r.Form, subj)
			return
		}
		s.renderLogin(w, r, r.Form)
	}
}

func (s *Server) authorizePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	s.mu.Lock()
	hash, ok := s.users[username]
	s.mu.Unlock()
	if !ok || !bcryptCompare(password, hash) {
		time.Sleep(400 * time.Millisecond) // constant-ish delay vs. user enum
		errText := "Invalid username or password"
		if preferZH(r) {
			errText = "用户名或密码不正确"
		}
		s.renderLogin(w, r, r.Form, errText)
		return
	}
	s.mu.Lock()
	sid := randomToken(32)
	s.sessions[sid] = session{Subject: username, ExpiresAt: s.now().Add(sessionTTL)}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name:     "codebridge_as_session",
		Value:    sid,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	s.issueCode(w, r, r.Form, username)
}

// validateAuthorizeRequest checks client_id (static confidential client,
// DCR-registered, or CIMD https URL), redirect_uri, PKCE and resource.
func (s *Server) validateAuthorizeRequest(form url.Values) (*authorizeRequest, error) {
	if rt := strings.TrimSpace(form.Get("response_type")); rt != "" && rt != "code" {
		return nil, errors.New("unsupported response_type; only code is supported")
	}
	req := &authorizeRequest{
		ClientID:      strings.TrimSpace(form.Get("client_id")),
		RedirectURI:   strings.TrimSpace(form.Get("redirect_uri")),
		CodeChallenge: strings.TrimSpace(form.Get("code_challenge")),
		Method:        strings.TrimSpace(form.Get("code_challenge_method")),
		Resource:      strings.TrimSpace(form.Get("resource")),
		State:         form.Get("state"),
	}
	if req.ClientID == "" || req.RedirectURI == "" {
		return nil, errors.New("client_id and redirect_uri are required")
	}
	allowed, isConfidential, err := s.lookupClientRedirectURIs(req.ClientID)
	if err != nil {
		return nil, err
	}
	if !redirectAllowed(allowed, req.RedirectURI) {
		return nil, fmt.Errorf("redirect_uri is not allowed for this client")
	}
	// Public clients must always use PKCE S256 (OAuth 2.1). Confidential
	// clients (which authenticate with client_secret on /token) may use PKCE
	// S256 (verified if present) or omit PKCE when the connector does not send
	// code_challenge. Plain PKCE is never accepted.
	if req.CodeChallenge != "" || req.Method != "" {
		if req.Method != "S256" || req.CodeChallenge == "" {
			return nil, errors.New("PKCE with S256 is required")
		}
	} else if !isConfidential {
		return nil, errors.New("PKCE with S256 is required")
	}
	if req.Resource == "" {
		req.Resource = s.currentResource()
	}
	return req, nil
}

// redirectAllowed matches the request redirect URI against the client's
// permitted list. Loopback redirects (RFC 8252) match on host+path with any
// port, because native clients such as Codex bind an ephemeral local port.
func redirectAllowed(allowed []string, want string) bool {
	wu, err := url.Parse(want)
	if err != nil {
		return false
	}
	for _, a := range allowed {
		if a == want {
			return true
		}
		au, err := url.Parse(a)
		if err != nil {
			continue
		}
		isLoopback := func(u *url.URL) bool {
			h := u.Hostname()
			return h == "127.0.0.1" || h == "localhost" || h == "::1"
		}
		if isLoopback(au) && isLoopback(wu) && au.Path == wu.Path {
			return true
		}
	}
	return false
}

type authorizeRequest struct {
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	Method        string
	Resource      string
	State         string
}

// lookupClientRedirectURIs resolves the client's permitted redirect URIs and
// whether the client authenticates with a client_secret.
func (s *Server) lookupClientRedirectURIs(clientID string) ([]string, bool, error) {
	if strings.HasPrefix(clientID, "https://") {
		doc, err := s.fetchCIMD(clientID)
		if err != nil {
			return nil, false, fmt.Errorf("client metadata: %w", err)
		}
		return doc.RedirectURIs, false, nil
	}
	s.mu.Lock()
	sc, okStatic := s.staticClients[clientID]
	dcr, okDCR := s.dcrClients[clientID]
	s.mu.Unlock()
	if okStatic {
		return append([]string(nil), sc.RedirectURIs...), sc.SecretHash != "", nil
	}
	if okDCR {
		return append([]string(nil), dcr.RedirectURIs...), dcr.SecretHash != "", nil
	}
	return nil, false, fmt.Errorf("unknown client_id")
}

func (s *Server) clientSecretHash(clientID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc, ok := s.staticClients[clientID]; ok {
		return sc.SecretHash
	}
	if dcr, ok := s.dcrClients[clientID]; ok {
		return dcr.SecretHash
	}
	return ""
}

func (s *Server) verifyClientSecret(clientID, clientSecret string) bool {
	expectedHash := s.clientSecretHash(clientID)
	if expectedHash == "" {
		return true
	}
	if clientSecret == "" {
		return false
	}
	gotHash := hashClientSecret(clientSecret)
	return subtle.ConstantTimeCompare([]byte(gotHash), []byte(expectedHash)) == 1
}

func hashClientSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func validateRedirectURIs(raw []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		u, err := url.Parse(entry)
		if err != nil || u.Scheme == "" || u.Hostname() == "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid redirect_uri %q", entry)
		}
		scheme := strings.ToLower(u.Scheme)
		host := strings.ToLower(u.Hostname())
		isLoopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
		if !isLoopback {
			if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
				isLoopback = true
			}
		}
		if scheme != "https" && !(scheme == "http" && isLoopback) {
			return nil, fmt.Errorf("redirect_uri %q must use https or a loopback http URL", entry)
		}
		if !seen[entry] {
			seen[entry] = true
			out = append(out, entry)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("at least one redirect_uri is required")
	}
	return out, nil
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func pkceS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
