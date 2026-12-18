package mcphub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/oauthresource"
)

// AuthMode controls which inbound client authentication mechanisms are active.
// Unauthenticated HTTP listeners are intentionally unsupported (fail closed).
type AuthMode string

const (
	AuthModeBearer AuthMode = "bearer"
	AuthModeOAuth  AuthMode = "oauth"
	AuthModeBoth   AuthMode = "both"
)

// ParseAuthMode validates a CLI/config auth mode string.
func ParseAuthMode(raw string) (AuthMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(AuthModeBearer):
		return AuthModeBearer, nil
	case string(AuthModeOAuth):
		return AuthModeOAuth, nil
	case string(AuthModeBoth):
		return AuthModeBoth, nil
	default:
		return "", fmt.Errorf("invalid auth mode %q (expected bearer, oauth, or both)", raw)
	}
}

// AccountMode determines how OAuth subjects map to tenant accounts.
type AccountMode string

const (
	// AccountModeSingleUser maps ONLY explicitly allowlisted subjects to
	// "default" and rejects every other subject (fail closed).
	AccountModeSingleUser AccountMode = "single_user"
	// AccountModeMultiAccount isolates tenants: explicit SubjectMap overrides
	// apply, and any unmapped subject resolves to its own account ID (never
	// silently collapsing into "default").
	AccountModeMultiAccount AccountMode = "multi_account"
)

// ParseAccountMode validates an account mode string.
func ParseAccountMode(raw string) (AccountMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case string(AccountModeSingleUser):
		return AccountModeSingleUser, nil
	case string(AccountModeMultiAccount):
		return AccountModeMultiAccount, nil
	default:
		return "", fmt.Errorf("invalid account mode %q (expected single_user or multi_account)", raw)
	}
}

// AccountResolver maps verified OAuth subjects to tenant accounts.
type AccountResolver struct {
	Mode            AccountMode
	AllowedSubjects map[string]bool
	SubjectMap      map[string]string
}

// Resolve converts an authenticated OAuth subject into its CodeBridge account_id.
func (r *AccountResolver) Resolve(subject string) (string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", errors.New("missing oauth subject")
	}
	if r == nil {
		return "", errors.New("account resolver not configured")
	}
	switch r.Mode {
	case AccountModeSingleUser:
		if len(r.AllowedSubjects) == 0 || !r.AllowedSubjects[subject] {
			return "", errors.New("oauth subject is not authorized for single_user account")
		}
		return authstore.DefaultAccount, nil
	case AccountModeMultiAccount:
		if len(r.AllowedSubjects) > 0 && !r.AllowedSubjects[subject] {
			return "", errors.New("oauth subject is not in allowed subjects")
		}
		if mapped := strings.TrimSpace(r.SubjectMap[subject]); mapped != "" {
			return mapped, nil
		}
		return subject, nil
	default:
		return "", fmt.Errorf("unsupported account mode %q", r.Mode)
	}
}

// AuthIdentity describes the authenticated caller for a hub MCP request.
type AuthIdentity struct {
	Kind          string // "bearer" or "oauth"
	AccountID     string
	Subject       string
	TokenID       string
	TokenLabel    string
	ClientID      string
	ClientName    string
	ScopeChannel  ScopeChannel
	AllowComputer bool
	AllowedHosts  []string
	Scopes        []string
}

// AllowsHost reports whether the identity is permitted to address hostID.
func (id AuthIdentity) AllowsHost(hostID string) bool {
	if len(id.AllowedHosts) == 0 {
		return true
	}
	hostID = strings.TrimSpace(hostID)
	for _, h := range id.AllowedHosts {
		if strings.TrimSpace(h) == hostID {
			return true
		}
	}
	return false
}

type authIdentityCtxKey struct{}

// WithAuthIdentity attaches id to ctx.
func WithAuthIdentity(ctx context.Context, id AuthIdentity) context.Context {
	return context.WithValue(ctx, authIdentityCtxKey{}, id)
}

// AuthIdentityFromContext extracts the authenticated hub identity from ctx.
func AuthIdentityFromContext(ctx context.Context) (AuthIdentity, bool) {
	if ctx == nil {
		return AuthIdentity{}, false
	}
	id, ok := ctx.Value(authIdentityCtxKey{}).(AuthIdentity)
	return id, ok && id.AccountID != ""
}

// HeaderClientName is the internal Unix-socket header carrying the resolved
// downstream MCP client display name (e.g. "Muse", "Gemini Web", "ChatGPT")
// from an authenticated Hub to codebridged for session audit attribution.
const HeaderClientName = "X-CodeBridge-Client-Name"

type callerClientNameCtxKey struct{}

// SanitizeClientName strips control characters, collapses surrounding space,
// and bounds raw to 128 UTF-8 bytes so it is safe in HTTP headers and audit logs.
func SanitizeClientName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	lastSpace := false
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if r == ' ' || r == '\t' {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if b.Len()+4 > 128 {
			break
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

// WithCallerClientName attaches a sanitized downstream MCP client display name to ctx.
func WithCallerClientName(ctx context.Context, name string) context.Context {
	clean := SanitizeClientName(name)
	if clean == "" {
		return ctx
	}
	return context.WithValue(ctx, callerClientNameCtxKey{}, clean)
}

// CallerClientNameFromContext extracts the downstream MCP client display name from ctx.
func CallerClientNameFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	name, _ := ctx.Value(callerClientNameCtxKey{}).(string)
	return name
}

// AuthConfig wires inbound authentication for the unified MCP Hub.
type AuthConfig struct {
	Mode               AuthMode
	PublicURL          string
	DynamicPublicURL   func() string // optional live public HTTPS URL (e.g. Cloudflare Tunnel)
	EmbeddedMode       bool
	Tokens             *TokenStore
	EmbeddedAS         *authserver.Server
	ExternalVerifier   *oauthresource.Verifier
	ExternalAuthServer string // issuer URL advertised in RFC 9728 when using ExternalVerifier
	OAuthResource      string // optional explicit RFC 8707 resource; defaults to PublicURL
	RequiredScope      string // optional required OAuth scope; accepts codebridge.mcp / codebridge.read by default
	ScopesSupported    []string
	AccountMode        AccountMode
	AllowedSubjects    []string
	SubjectAccountMap  map[string]string
	OAuthAllowComputer bool
}

// Authenticator enforces Bearer and/or OAuth 2.1 authentication and serves
// RFC 9728 Protected Resource Metadata.
type Authenticator struct {
	cfg      AuthConfig
	resolver *AccountResolver
}

// NewAuthenticator validates AuthConfig fail-closed and constructs an Authenticator.
func NewAuthenticator(cfg AuthConfig) (*Authenticator, error) {
	mode, err := ParseAuthMode(string(cfg.Mode))
	if err != nil {
		return nil, err
	}
	cfg.Mode = mode
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	cfg.OAuthResource = strings.TrimRight(strings.TrimSpace(cfg.OAuthResource), "/")
	cfg.ExternalAuthServer = strings.TrimRight(strings.TrimSpace(cfg.ExternalAuthServer), "/")

	if cfg.Mode == AuthModeBearer || cfg.Mode == AuthModeBoth {
		if cfg.Tokens == nil {
			return nil, errors.New("bearer auth mode requires a token store")
		}
	}
	oauthEnabled := cfg.Mode == AuthModeOAuth || cfg.Mode == AuthModeBoth
	if oauthEnabled {
		if cfg.EmbeddedAS == nil && cfg.ExternalVerifier == nil {
			return nil, errors.New("oauth auth mode requires either EmbeddedAS or ExternalVerifier")
		}
		if cfg.PublicURL == "" && cfg.EmbeddedAS != nil {
			cfg.PublicURL = cfg.EmbeddedAS.Issuer()
		}
	}
	if len(cfg.ScopesSupported) == 0 {
		if cfg.EmbeddedAS != nil {
			cfg.ScopesSupported = cfg.EmbeddedAS.ScopesSupported()
		} else {
			cfg.ScopesSupported = []string{"codebridge.mcp", "codebridge.read"}
		}
	}

	allowed := map[string]bool{}
	for _, sub := range cfg.AllowedSubjects {
		if sub = strings.TrimSpace(sub); sub != "" {
			allowed[sub] = true
		}
	}

	acctMode := cfg.AccountMode
	if acctMode == "" {
		// Default mode selection per architecture decision:
		// single_user when embedded AS has exactly 1 user and no external IdP / account map;
		// multi_account otherwise (strict tenant isolation).
		if cfg.ExternalVerifier == nil && len(cfg.SubjectAccountMap) == 0 && cfg.EmbeddedAS != nil && len(cfg.EmbeddedAS.Usernames()) == 1 {
			acctMode = AccountModeSingleUser
		} else {
			acctMode = AccountModeMultiAccount
		}
	}
	if acctMode == AccountModeSingleUser && len(allowed) == 0 && cfg.EmbeddedAS != nil && len(cfg.EmbeddedAS.Usernames()) == 1 {
		allowed[cfg.EmbeddedAS.Usernames()[0]] = true
	}

	return &Authenticator{
		cfg: cfg,
		resolver: &AccountResolver{
			Mode:            acctMode,
			AllowedSubjects: allowed,
			SubjectMap:      cfg.SubjectAccountMap,
		},
	}, nil
}

// OAuthEnabled reports whether OAuth 2.1 authentication is active.
func (a *Authenticator) OAuthEnabled() bool {
	return a != nil && (a.cfg.Mode == AuthModeOAuth || a.cfg.Mode == AuthModeBoth)
}

// BearerEnabled reports whether static revocable Bearer tokens are active.
func (a *Authenticator) BearerEnabled() bool {
	return a != nil && (a.cfg.Mode == AuthModeBearer || a.cfg.Mode == AuthModeBoth)
}

// AuthenticateRequest verifies inbound credentials and writes 401 +
// WWW-Authenticate on failure. resourcePath is the MCP endpoint path (e.g.
// "/mcp", "/sse", or "/hosts/macbook-pro/mcp").
func (a *Authenticator) AuthenticateRequest(w http.ResponseWriter, r *http.Request, resourcePath string) (AuthIdentity, bool) {
	if a == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return AuthIdentity{}, false
	}

	rawToken, fromAPIKey := extractRequestToken(r)
	if rawToken == "" {
		a.writeUnauthorized(w, r, resourcePath, "missing bearer token")
		return AuthIdentity{}, false
	}

	// 1. Static revocable Bearer / API Key path (cbk_... prefix).
	if strings.HasPrefix(rawToken, "cbk_") {
		if !a.BearerEnabled() {
			a.writeUnauthorized(w, r, resourcePath, "bearer token auth disabled")
			return AuthIdentity{}, false
		}
		rec, ok := a.cfg.Tokens.VerifyToken(rawToken)
		if !ok {
			a.writeUnauthorized(w, r, resourcePath, "invalid or revoked bearer token")
			return AuthIdentity{}, false
		}
		if rec.ScopeChannel == ScopeChannelLocalMCP {
			// Defense in depth: local_mcp tokens are strictly confined to
			// direct loopback requests against an Embedded hub (never proxied,
			// never remote peer, never Split mode).
			if !a.cfg.EmbeddedMode || !isDirectLoopbackRequest(r) {
				a.writeUnauthorized(w, r, resourcePath, "local_mcp token requires direct loopback embedded access")
				return AuthIdentity{}, false
			}
		}
		return AuthIdentity{
			Kind:          "bearer",
			AccountID:     rec.AccountID,
			Subject:       rec.TokenID,
			TokenID:       rec.TokenID,
			TokenLabel:    rec.Label,
			ScopeChannel:  rec.ScopeChannel,
			AllowComputer: rec.AllowComputer,
			AllowedHosts:  append([]string(nil), rec.AllowedHosts...),
		}, true
	}

	// X-API-Key only accepts cbk_... tokens; OAuth JWTs must arrive via Authorization: Bearer.
	if fromAPIKey || !a.OAuthEnabled() {
		a.writeUnauthorized(w, r, resourcePath, "invalid credentials")
		return AuthIdentity{}, false
	}

	// 2. OAuth 2.1 JWT verification (Embedded AS or External JWKS).
	id, err := a.verifyOAuthToken(r.Context(), rawToken, r, resourcePath)
	if err != nil {
		a.writeUnauthorized(w, r, resourcePath, "invalid oauth access token")
		return AuthIdentity{}, false
	}
	return id, true
}

// ClientDisplayName resolves the latest operator-configured display name
// (including account note) for an OAuth client ID from the embedded AS.
func (a *Authenticator) ClientDisplayName(clientID string) string {
	if a == nil || a.cfg.EmbeddedAS == nil {
		return ""
	}
	return a.cfg.EmbeddedAS.ClientDisplayName(clientID)
}

func (a *Authenticator) verifyOAuthToken(ctx context.Context, rawToken string, r *http.Request, resourcePath string) (AuthIdentity, error) {
	var (
		subject    string
		clientID   string
		clientName string
		scopes     []string
	)

	if a.cfg.EmbeddedAS != nil {
		candidates := a.acceptedAudiences(resourcePath)
		var lastErr error
		verified := false
		for _, aud := range candidates {
			info, err := a.cfg.EmbeddedAS.VerifyAccessToken(rawToken, aud)
			if err == nil {
				subject = info.Subject
				clientID = info.ClientID
				clientName = a.cfg.EmbeddedAS.ClientDisplayName(info.ClientID)
				scopes = info.Scopes
				verified = true
				break
			}
			lastErr = err
		}
		if !verified {
			if a.cfg.ExternalVerifier == nil {
				return AuthIdentity{}, lastErr
			}
		}
	}

	if subject == "" && a.cfg.ExternalVerifier != nil {
		info, err := a.cfg.ExternalVerifier.Verify(ctx, rawToken, r)
		if err != nil {
			return AuthIdentity{}, err
		}
		subject = info.UserID
		scopes = info.Scopes
	}

	if subject == "" {
		return AuthIdentity{}, errors.New("oauth verification failed")
	}

	if !a.scopeSatisfied(scopes) {
		return AuthIdentity{}, errors.New("insufficient oauth scope")
	}

	accountID, err := a.resolver.Resolve(subject)
	if err != nil {
		return AuthIdentity{}, err
	}

	return AuthIdentity{
		Kind:          "oauth",
		AccountID:     accountID,
		Subject:       subject,
		ClientID:      clientID,
		ClientName:    clientName,
		ScopeChannel:  ScopeChannelRemoteAI,
		AllowComputer: a.cfg.OAuthAllowComputer,
		Scopes:        scopes,
	}, nil
}

func (a *Authenticator) acceptedAudiences(resourcePath string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimRight(strings.TrimSpace(s), "/")
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	addBase := func(base string) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			return
		}
		add(base)
		rp := strings.TrimSpace(resourcePath)
		if rp == "" || rp == "/" {
			// Root "/" serves the same Streamable HTTP MCP endpoint as "/mcp",
			// so accept tokens minted for either the root base URL or "/mcp".
			add(base + "/mcp")
			return
		}
		if !strings.HasPrefix(rp, "/") {
			rp = "/" + rp
		}
		add(base + rp)
	}
	if a.cfg.OAuthResource != "" {
		add(a.cfg.OAuthResource)
	}
	addBase(a.cfg.PublicURL)
	if a.cfg.DynamicPublicURL != nil {
		addBase(a.cfg.DynamicPublicURL())
	}
	if a.cfg.EmbeddedAS != nil {
		addBase(a.cfg.EmbeddedAS.Issuer())
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func (a *Authenticator) scopeSatisfied(granted []string) bool {
	if req := strings.TrimSpace(a.cfg.RequiredScope); req != "" {
		if slices.Contains(granted, req) {
			return true
		}
		// Compatibility bridge between universal codebridge.mcp and legacy codebridge.read.
		if req == "codebridge.mcp" && slices.Contains(granted, "codebridge.read") {
			return true
		}
		return false
	}
	return true
}

func (a *Authenticator) writeUnauthorized(w http.ResponseWriter, r *http.Request, resourcePath, _ string) {
	if a.OAuthEnabled() {
		base := a.effectivePublicURL(r)
		metaPath := "/.well-known/oauth-protected-resource"
		if rp := strings.TrimSpace(resourcePath); rp != "" && rp != "/" {
			if !strings.HasPrefix(rp, "/") {
				rp = "/" + rp
			}
			metaPath += rp
		}
		scope := "codebridge.mcp"
		if len(a.cfg.ScopesSupported) > 0 {
			scope = a.cfg.ScopesSupported[0]
		}
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s%s", scope="%s"`, base, metaPath, scope))
	} else {
		w.Header().Set("WWW-Authenticate", `Bearer realm="CodeBridge"`)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// ProtectedResourceMetadataHandler serves RFC 9728 OAuth Protected Resource
// Metadata for /.well-known/oauth-protected-resource and any path suffix
// (such as /mcp or /hosts/{host_id}/mcp).
func (a *Authenticator) ProtectedResourceMetadataHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !a.OAuthEnabled() {
			http.NotFound(w, r)
			return
		}
		base := a.effectivePublicURL(r)
		const prefix = "/.well-known/oauth-protected-resource"
		suffix := strings.TrimPrefix(r.URL.Path, prefix)
		resource := base
		if suffix != "" && suffix != "/" {
			if !strings.HasPrefix(suffix, "/") {
				suffix = "/" + suffix
			}
			resource = base + suffix
		}
		var authServers []string
		if a.cfg.EmbeddedAS != nil {
			if iss := strings.TrimSpace(a.cfg.EmbeddedAS.Issuer()); iss != "" {
				authServers = append(authServers, iss)
			}
		}
		if a.cfg.ExternalAuthServer != "" && !slices.Contains(authServers, a.cfg.ExternalAuthServer) {
			authServers = append(authServers, a.cfg.ExternalAuthServer)
		}
		if len(authServers) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":             "temporarily_unavailable",
				"error_description": "OAuth authorization server URL is not ready; configure Public URL or start Cloudflare Tunnel",
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":                 resource,
			"resource_name":            "CodeBridge",
			"authorization_servers":    authServers,
			"scopes_supported":         a.cfg.ScopesSupported,
			"bearer_methods_supported": []string{"header"},
		})
	}
}

func (a *Authenticator) effectivePublicURL(r *http.Request) string {
	if a.cfg.PublicURL != "" {
		return a.cfg.PublicURL
	}
	if a.cfg.DynamicPublicURL != nil {
		if dyn := strings.TrimRight(strings.TrimSpace(a.cfg.DynamicPublicURL()), "/"); dyn != "" {
			return dyn
		}
	}
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	host := "127.0.0.1"
	if r != nil && strings.TrimSpace(r.Host) != "" {
		host = strings.TrimSpace(r.Host)
	}
	return scheme + "://" + host
}

func extractRequestToken(r *http.Request) (token string, fromAPIKey bool) {
	if r == nil {
		return "", false
	}
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); authz != "" {
		parts := strings.SplitN(authz, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			if tok := strings.TrimSpace(parts[1]); tok != "" {
				return tok, false
			}
		}
	}
	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		return apiKey, true
	}
	return "", false
}

func isDirectLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	// Any reverse-proxy forwarding header disqualifies direct local_mcp access.
	for _, hdr := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP", "CF-Connecting-IP"} {
		if strings.TrimSpace(r.Header.Get(hdr)) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
