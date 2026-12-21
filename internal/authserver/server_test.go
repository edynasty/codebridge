package authserver

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestUniversalScopesBrandingAndVerifyAccessToken(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("super-secret-pw"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, err := New(Config{
		Issuer:    "https://hub.example.com/",
		Users:     map[string]string{"alice": string(hash)},
		KeyPath:   filepath.Join(dir, "nested", "as-key.pem"),
		StorePath: filepath.Join(dir, "nested", "as-store.json"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Metadata must normalize trailing slash and advertise universal + compat scopes.
	metaRec := httptest.NewRecorder()
	s.Metadata()(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("metadata status = %d", metaRec.Code)
	}
	var meta struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		ScopesSupported       []string `json:"scopes_supported"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if meta.Issuer != "https://hub.example.com" {
		t.Fatalf("issuer = %q, want trimmed https://hub.example.com", meta.Issuer)
	}
	if meta.AuthorizationEndpoint != "https://hub.example.com/authorize" {
		t.Fatalf("authorization_endpoint = %q", meta.AuthorizationEndpoint)
	}
	if !slices.Contains(meta.ScopesSupported, "codebridge.mcp") || !slices.Contains(meta.ScopesSupported, "codebridge.read") {
		t.Fatalf("scopes_supported = %v, want codebridge.mcp and codebridge.read", meta.ScopesSupported)
	}

	// Custom scopes override defaults.
	sCustom, err := New(Config{
		Issuer:          "https://hub.example.com",
		Users:           map[string]string{"alice": string(hash)},
		ScopesSupported: []string{"custom.scope"},
		KeyPath:         filepath.Join(dir, "c-key.pem"),
		StorePath:       filepath.Join(dir, "c-store.json"),
	})
	if err != nil {
		t.Fatalf("New custom: %v", err)
	}
	metaRec2 := httptest.NewRecorder()
	sCustom.Metadata()(metaRec2, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	var meta2 struct {
		ScopesSupported []string `json:"scopes_supported"`
	}
	_ = json.Unmarshal(metaRec2.Body.Bytes(), &meta2)
	if !slices.Equal(meta2.ScopesSupported, []string{"custom.scope"}) {
		t.Fatalf("custom scopes_supported = %v, want [custom.scope]", meta2.ScopesSupported)
	}

	// Register a DCR client with RFC 8252 loopback redirect (e.g. Muse / Gemini / Codex).
	regRec := httptest.NewRecorder()
	s.Register()(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1/callback"]}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)

	// GET /authorize renders neutral CodeBridge login page without ChatGPT branding.
	authQ := url.Values{
		"client_id":             {reg.ClientID},
		"redirect_uri":          {"http://127.0.0.1:41234/callback"},
		"code_challenge":        {pkceS256("verifier-universal-12345")},
		"code_challenge_method": {"S256"},
		"resource":              {"https://hub.example.com/mcp"},
	}
	getRec := httptest.NewRecorder()
	s.Authorize()(getRec, httptest.NewRequest(http.MethodGet, "/authorize?"+authQ.Encode(), nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /authorize status = %d: %s", getRec.Code, getRec.Body.String())
	}
	bodyLower := strings.ToLower(getRec.Body.String())
	if !strings.Contains(bodyLower, "codebridge") || strings.Contains(bodyLower, "chatgpt") {
		t.Fatalf("login page should use neutral CodeBridge branding, got: %s", getRec.Body.String())
	}

	// POST /authorize issues code, then /token exchanges it, and VerifyAccessToken validates it.
	authQ.Set("username", "alice")
	authQ.Set("password", "super-secret-pw")
	postReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authQ.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	s.Authorize()(postRec, postReq)
	if postRec.Code != http.StatusFound {
		t.Fatalf("POST /authorize status = %d", postRec.Code)
	}
	loc, err := url.Parse(postRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("iss") != "https://hub.example.com" {
		t.Fatalf("unexpected redirect location: %s", loc.String())
	}

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {"verifier-universal-12345"},
		"client_id":     {reg.ClientID},
		"redirect_uri":  {"http://127.0.0.1:41234/callback"},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	s.Token()(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("POST /token status = %d: %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)
	if tokResp.AccessToken == "" {
		t.Fatalf("empty access_token: %s", tokRec.Body.String())
	}
	if tokResp.Scope != "codebridge.mcp" {
		t.Fatalf("default scope = %q, want codebridge.mcp", tokResp.Scope)
	}

	info, err := s.VerifyAccessToken(tokResp.AccessToken, "https://hub.example.com/mcp")
	if err != nil {
		t.Fatalf("VerifyAccessToken: %v", err)
	}
	if info.Subject != "alice" || !slices.Contains(info.Scopes, "codebridge.mcp") {
		t.Fatalf("unexpected verified info: %+v", info)
	}
	if _, err := s.VerifyAccessToken(tokResp.AccessToken, "https://other.example.com/mcp"); err == nil {
		t.Fatal("VerifyAccessToken must reject mismatched audience")
	}
}

func TestDynamicIssuerAndStaticConfidentialClients(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("pw-gemini-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	storePath := filepath.Join(dir, "as-store.json")
	keyPath := filepath.Join(dir, "as-key.pem")

	var liveIssuer atomic.Value
	liveIssuer.Store("")

	s, err := New(Config{
		IssuerFunc: func() string { return liveIssuer.Load().(string) },
		Users:      map[string]string{"admin": string(hash)},
		KeyPath:    keyPath,
		StorePath:  storePath,
	})
	if err != nil {
		t.Fatalf("New with dynamic issuer: %v", err)
	}

	// Before Cloudflare Quick Tunnel publishes a URL, metadata returns 503 with CORS headers.
	rec503 := httptest.NewRecorder()
	s.Metadata()(rec503, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("metadata before issuer ready = %d, want 503", rec503.Code)
	}
	if rec503.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS wildcard header on metadata")
	}

	// Simulate Quick Tunnel coming online with a random trycloudflare.com URL.
	liveIssuer.Store("https://alpha-bravo.trycloudflare.com/")
	metaRec := httptest.NewRecorder()
	s.Metadata()(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("metadata after issuer ready = %d: %s", metaRec.Code, metaRec.Body.String())
	}
	var meta struct {
		Issuer      string   `json:"issuer"`
		AuthMethods []string `json:"token_endpoint_auth_methods_supported"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Issuer != "https://alpha-bravo.trycloudflare.com" {
		t.Fatalf("issuer = %q", meta.Issuer)
	}
	if !slices.Contains(meta.AuthMethods, "client_secret_basic") || !slices.Contains(meta.AuthMethods, "client_secret_post") {
		t.Fatalf("expected confidential auth methods in metadata, got %v", meta.AuthMethods)
	}

	// Create a static confidential client (matching Gemini Web's Client ID + Client Secret + Redirect URI).
	clientRec, clientSecret, err := s.CreateStaticClient("Gemini Web", []string{"https://gemini.google.com/u/0/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClient: %v", err)
	}
	if !strings.HasPrefix(clientRec.ClientID, "cb-client-") || !strings.HasPrefix(clientSecret, "cbs_") {
		t.Fatalf("unexpected static client credentials: id=%q secret=%q", clientRec.ClientID, clientSecret)
	}
	// Verify plaintext client_secret is NEVER written to disk.
	rawStore, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(rawStore), clientSecret) {
		t.Fatal("plaintext client_secret leaked into store file!")
	}
	if initial := s.ListClients(); len(initial) != 1 || initial[0].Authorized {
		t.Fatalf("client should not be marked authorized before token exchange: %+v", initial)
	}

	// Authorize without PKCE (confidential connector flow) and verify code issuance.
	authForm := url.Values{
		"response_type": {"code"},
		"client_id":     {clientRec.ClientID},
		"redirect_uri":  {"https://gemini.google.com/u/0/oauth/callback"},
		"state":         {"st-42"},
		"username":      {"admin"},
		"password":      {"pw-gemini-123"},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	s.Authorize()(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("POST /authorize status = %d: %s", authRec.Code, authRec.Body.String())
	}
	loc, _ := url.Parse(authRec.Header().Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("iss") != "https://alpha-bravo.trycloudflare.com" || loc.Query().Get("state") != "st-42" {
		t.Fatalf("unexpected authorize redirect: %s", loc.String())
	}

	// Wrong client_secret must return 401 invalid_client and MUST NOT burn the code.
	badTokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {clientRec.ClientID},
		"client_secret": {"cbs_wrong_secret"},
		"redirect_uri":  {"https://gemini.google.com/u/0/oauth/callback"},
	}
	badTokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(badTokForm.Encode()))
	badTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badTokRec := httptest.NewRecorder()
	s.Token()(badTokRec, badTokReq)
	if badTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong client_secret status = %d, want 401", badTokRec.Code)
	}

	// Valid client_secret via HTTP Basic Auth (client_secret_basic) succeeds using the unburned code!
	goodTokForm := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {"https://gemini.google.com/u/0/oauth/callback"},
	}
	goodTokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(goodTokForm.Encode()))
	goodTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	goodTokReq.SetBasicAuth(clientRec.ClientID, clientSecret)
	goodTokRec := httptest.NewRecorder()
	s.Token()(goodTokRec, goodTokReq)
	if goodTokRec.Code != http.StatusOK {
		t.Fatalf("BasicAuth /token status = %d: %s", goodTokRec.Code, goodTokRec.Body.String())
	}
	var tokResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(goodTokRec.Body.Bytes(), &tokResp)
	info, err := s.VerifyAccessToken(tokResp.AccessToken, "https://alpha-bravo.trycloudflare.com")
	if err != nil {
		t.Fatalf("VerifyAccessToken dynamic issuer: %v", err)
	}
	if info.Subject != "admin" || info.ClientID != clientRec.ClientID {
		t.Fatalf("unexpected token info: %+v", info)
	}

	// Reload from disk and verify static client + refresh token survive restart, then DeleteClient revokes both.
	sReloaded, err := New(Config{
		IssuerFunc: func() string { return liveIssuer.Load().(string) },
		Users:      map[string]string{"admin": string(hash)},
		KeyPath:    keyPath,
		StorePath:  storePath,
	})
	if err != nil {
		t.Fatalf("reload New: %v", err)
	}
	clients := sReloaded.ListClients()
	if len(clients) != 1 || clients[0].ClientID != clientRec.ClientID || clients[0].Kind != "static" || !clients[0].HasSecret || !clients[0].Authorized {
		t.Fatalf("unexpected reloaded clients (want authorized=true): %+v", clients)
	}
	if !sReloaded.IsClientActive(clientRec.ClientID) {
		t.Fatal("IsClientActive = false before DeleteClient, want true")
	}
	if !sReloaded.IsClientActive("https://chatgpt.com/connector_platform_oauth_redirect") {
		t.Fatal("IsClientActive(CIMD https URL) = false, want true")
	}
	if !sReloaded.DeleteClient(clientRec.ClientID) {
		t.Fatal("DeleteClient returned false")
	}
	if sReloaded.IsClientActive(clientRec.ClientID) {
		t.Fatal("IsClientActive = true after DeleteClient, want false")
	}
	if _, err := sReloaded.VerifyAccessToken(tokResp.AccessToken, "https://alpha-bravo.trycloudflare.com"); err == nil {
		t.Fatal("VerifyAccessToken must reject previously issued access token after DeleteClient")
	}
	refreshForm := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tokResp.RefreshToken},
		"client_id":     {clientRec.ClientID},
		"client_secret": {clientSecret},
	}
	refreshReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(refreshForm.Encode()))
	refreshReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	refreshRec := httptest.NewRecorder()
	sReloaded.Token()(refreshRec, refreshReq)
	if refreshRec.Code == http.StatusOK {
		t.Fatal("refresh token should have been revoked when static client was deleted")
	}
}

func TestDCRConfidentialClientFlow(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("pw-dcr"), bcrypt.MinCost)
	dir := t.TempDir()
	s, err := New(Config{
		Issuer:    "https://dcr.example.com",
		Users:     map[string]string{"admin": string(hash)},
		KeyPath:   filepath.Join(dir, "k.pem"),
		StorePath: filepath.Join(dir, "s.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	regRec := httptest.NewRecorder()
	s.Register()(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{
		"client_name": "Gemini DCR",
		"redirect_uris": ["https://gemini.google.com/callback"],
		"token_endpoint_auth_method": "client_secret_post"
	}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("DCR confidential status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthMethod   string `json:"token_endpoint_auth_method"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)
	if reg.ClientID == "" || !strings.HasPrefix(reg.ClientSecret, "cbs_") || reg.AuthMethod != "client_secret_post" {
		t.Fatalf("unexpected confidential DCR response: %+v", reg)
	}
	if got := s.ClientDisplayName(reg.ClientID); got != "Gemini DCR" {
		t.Fatalf("ClientDisplayName(DCR) = %q, want Gemini DCR", got)
	}
	staticRec, _, err := s.CreateStaticClient("Gemini Web", []string{"https://gemini.google.com/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClient: %v", err)
	}
	if got := s.ClientDisplayName(staticRec.ClientID); got != "Gemini Web" {
		t.Fatalf("ClientDisplayName(static) = %q, want Gemini Web", got)
	}
	if got := s.ClientDisplayName("https://chatgpt.com/oauth/client.json"); got != "ChatGPT" {
		t.Fatalf("ClientDisplayName(builtin CIMD) = %q, want ChatGPT", got)
	}
	if got := s.ClientDisplayName("cb-nonexistent"); got != "" {
		t.Fatalf("ClientDisplayName(unknown) = %q, want empty", got)
	}
}

func TestClientAccountNotesAndMultipleAccounts(t *testing.T) {
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	cfg := Config{
		Issuer:    "https://cb.example.com",
		Users:     map[string]string{"admin": string(hash)},
		KeyPath:   filepath.Join(dir, "key.pem"),
		StorePath: filepath.Join(dir, "store.json"),
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	work, _, err := s.CreateStaticClientWithNote("Gemini Web", "Work Account", []string{"https://gemini.google.com/u/0/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClientWithNote work: %v", err)
	}
	personal, _, err := s.CreateStaticClientWithNote("Gemini Web", "Personal", []string{"https://gemini.google.com/u/1/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClientWithNote personal: %v", err)
	}
	if work.ClientID == personal.ClientID {
		t.Fatalf("expected distinct client_ids for multiple accounts")
	}
	if got := s.ClientDisplayName(work.ClientID); got != "Gemini Web · Work Account" {
		t.Fatalf("ClientDisplayName(work) = %q", got)
	}
	if got := s.ClientDisplayName(personal.ClientID); got != "Gemini Web · Personal" {
		t.Fatalf("ClientDisplayName(personal) = %q", got)
	}

	// Register a DCR client (e.g. Muse) and attach an account note afterwards.
	regRec := httptest.NewRecorder()
	s.Register().ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{
		"client_name": "Muse",
		"redirect_uris": ["https://agent.meta.ai/api/hatch/oauth/callback"]
	}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("DCR register status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)

	museNote := "主账号"
	updated, err := s.UpdateClient(reg.ClientID, nil, &museNote)
	if err != nil {
		t.Fatalf("UpdateClient DCR note: %v", err)
	}
	if updated.Note != "主账号" || s.ClientDisplayName(reg.ClientID) != "Muse · 主账号" {
		t.Fatalf("unexpected updated DCR client: %+v display=%q", updated, s.ClientDisplayName(reg.ClientID))
	}

	// Reload from persisted store and verify notes survive restart.
	s2, err := New(cfg)
	if err != nil {
		t.Fatalf("reload New: %v", err)
	}
	if got := s2.ClientDisplayName(reg.ClientID); got != "Muse · 主账号" {
		t.Fatalf("reloaded ClientDisplayName(DCR) = %q, want Muse · 主账号", got)
	}
	if got := s2.ClientDisplayName(work.ClientID); got != "Gemini Web · Work Account" {
		t.Fatalf("reloaded ClientDisplayName(work) = %q", got)
	}

	// Clearing a note restores the base display name.
	empty := ""
	cleared, err := s2.UpdateClient(reg.ClientID, nil, &empty)
	if err != nil {
		t.Fatalf("clear note: %v", err)
	}
	if cleared.Note != "" || s2.ClientDisplayName(reg.ClientID) != "Muse" {
		t.Fatalf("expected cleared note, got %+v display=%q", cleared, s2.ClientDisplayName(reg.ClientID))
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRefreshTokenNonRotatingValidationAndLogging(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("pw-gemini-secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "k.pem")
	storePath := filepath.Join(dir, "s.json")

	var logBuf lockedBuffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var nowUnix atomic.Int64
	baseTime := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	nowUnix.Store(baseTime.Unix())

	newServer := func() *Server {
		t.Helper()
		srv, err := New(Config{
			Issuer:    "https://cb.example.com",
			Resource:  "https://cb.example.com/mcp",
			Users:     map[string]string{"admin": string(hash)},
			KeyPath:   keyPath,
			StorePath: storePath,
			Logger:    logger,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		srv.now = func() time.Time { return time.Unix(nowUnix.Load(), 0).UTC() }
		return srv
	}

	s := newServer()
	gemini, geminiSecret, err := s.CreateStaticClient("Gemini Web", []string{"https://oauth-redirect.googleusercontent.com/r/test"})
	if err != nil {
		t.Fatalf("CreateStaticClient gemini: %v", err)
	}
	other, otherSecret, err := s.CreateStaticClient("Other App", []string{"https://other.example.com/cb"})
	if err != nil {
		t.Fatalf("CreateStaticClient other: %v", err)
	}

	verifier := "verifier-refresh-non-rotating-12345"
	authForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {gemini.ClientID},
		"redirect_uri":          {"https://oauth-redirect.googleusercontent.com/r/test"},
		"code_challenge":        {pkceS256(verifier)},
		"code_challenge_method": {"S256"},
		"username":              {"admin"},
		"password":              {"pw-gemini-secret"},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	s.Authorize()(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("POST /authorize status = %d: %s", authRec.Code, authRec.Body.String())
	}
	loc, _ := url.Parse(authRec.Header().Get("Location"))
	code := loc.Query().Get("code")

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {"https://oauth-redirect.googleusercontent.com/r/test"},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.SetBasicAuth(gemini.ClientID, geminiSecret)
	tokRec := httptest.NewRecorder()
	s.Token()(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("initial /token status = %d: %s", tokRec.Code, tokRec.Body.String())
	}
	var tok1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tok1); err != nil {
		t.Fatal(err)
	}
	if tok1.AccessToken == "" || tok1.RefreshToken == "" {
		t.Fatalf("expected access and refresh tokens, got %+v", tok1)
	}

	callRefresh := func(srv *Server, clientID, secret, rt string, useBasic bool) *httptest.ResponseRecorder {
		form := url.Values{"grant_type": {"refresh_token"}}
		if rt != "" {
			form.Set("refresh_token", rt)
		}
		if !useBasic {
			form.Set("client_id", clientID)
			form.Set("client_secret", secret)
		}
		req := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if useBasic {
			req.SetBasicAuth(clientID, secret)
		}
		rec := httptest.NewRecorder()
		srv.Token()(rec, req)
		return rec
	}

	// 1. Missing refresh_token returns 400 invalid_request without affecting stored grant.
	if rec := callRefresh(s, gemini.ClientID, geminiSecret, "", true); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
		t.Fatalf("missing refresh_token = %d %s, want 400 invalid_request", rec.Code, rec.Body.String())
	}

	// 2. Wrong client_secret returns 401 invalid_client and preserves the refresh grant.
	if rec := callRefresh(s, gemini.ClientID, "cbs_wrong_secret", tok1.RefreshToken, false); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "invalid_client") {
		t.Fatalf("wrong secret = %d %s, want 401 invalid_client", rec.Code, rec.Body.String())
	}

	// 3. Mismatched client_id returns 400 invalid_grant and MUST NOT delete the owner's refresh token.
	if rec := callRefresh(s, other.ClientID, otherSecret, tok1.RefreshToken, true); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Fatalf("client_id mismatch = %d %s, want 400 invalid_grant", rec.Code, rec.Body.String())
	}

	// 4. First refresh (Basic Auth) returns the exact same refresh_token and a valid access_token.
	nowUnix.Store(baseTime.Add(2 * time.Hour).Unix())
	ref1Rec := callRefresh(s, gemini.ClientID, geminiSecret, tok1.RefreshToken, true)
	if ref1Rec.Code != http.StatusOK {
		t.Fatalf("first refresh status = %d: %s", ref1Rec.Code, ref1Rec.Body.String())
	}
	var ref1 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(ref1Rec.Body.Bytes(), &ref1)
	if ref1.RefreshToken != tok1.RefreshToken {
		t.Fatalf("refresh_token rotated on first refresh: got %q, want %q", ref1.RefreshToken, tok1.RefreshToken)
	}
	if _, err := s.VerifyAccessToken(ref1.AccessToken, "https://cb.example.com/mcp"); err != nil {
		t.Fatalf("VerifyAccessToken(ref1): %v", err)
	}

	// 5. Refresh at +25d extends expiry in place; token remains valid at +35d (past original 30d window).
	nowUnix.Store(baseTime.Add(25 * 24 * time.Hour).Unix())
	ref2Rec := callRefresh(s, gemini.ClientID, geminiSecret, tok1.RefreshToken, false)
	if ref2Rec.Code != http.StatusOK {
		t.Fatalf("refresh at +25d status = %d: %s", ref2Rec.Code, ref2Rec.Body.String())
	}
	var ref2 struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(ref2Rec.Body.Bytes(), &ref2)
	if ref2.RefreshToken != tok1.RefreshToken {
		t.Fatalf("refresh_token rotated at +25d")
	}

	// Reload from disk and verify the extended expiry survived persistence.
	sReloaded := newServer()
	nowUnix.Store(baseTime.Add(35 * 24 * time.Hour).Unix())
	ref3Rec := callRefresh(sReloaded, gemini.ClientID, geminiSecret, tok1.RefreshToken, true)
	if ref3Rec.Code != http.StatusOK {
		t.Fatalf("refresh at +35d after reload status = %d: %s", ref3Rec.Code, ref3Rec.Body.String())
	}
	var ref3 struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(ref3Rec.Body.Bytes(), &ref3)
	if ref3.RefreshToken != tok1.RefreshToken {
		t.Fatalf("refresh_token rotated at +35d")
	}

	// 6. Concurrent refreshes with the same token all succeed and return the same token.
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan string, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := callRefresh(sReloaded, gemini.ClientID, geminiSecret, tok1.RefreshToken, true)
			if rec.Code != http.StatusOK {
				errs <- rec.Body.String()
				return
			}
			var out struct {
				RefreshToken string `json:"refresh_token"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.RefreshToken != tok1.RefreshToken {
				errs <- "unexpected refresh_token in concurrent response"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatalf("concurrent refresh failed: %s", msg)
	}

	// 7. After expiry (+30d+1m from last refresh), the token is rejected and removed.
	nowUnix.Store(baseTime.Add(35*24*time.Hour + refreshTokenTTL + time.Minute).Unix())
	expRec := callRefresh(sReloaded, gemini.ClientID, geminiSecret, tok1.RefreshToken, true)
	if expRec.Code != http.StatusBadRequest || !strings.Contains(expRec.Body.String(), "invalid_grant") {
		t.Fatalf("expired refresh = %d %s, want 400 invalid_grant", expRec.Code, expRec.Body.String())
	}
	sAfterExp := newServer()
	sAfterExp.mu.Lock()
	_, stillPresent := sAfterExp.refresh[tok1.RefreshToken]
	sAfterExp.mu.Unlock()
	if stillPresent {
		t.Fatal("expired refresh_token should have been pruned from persisted store")
	}

	// 8. Verify structured logs contain diagnostic metadata and zero secret material.
	logs := logBuf.String()
	for _, want := range []string{
		"oauth token request",
		"grant_type=authorization_code",
		"grant_type=refresh_token",
		"client_id=" + gemini.ClientID,
		`client_name="Gemini Web"`,
		"auth_method=client_secret_basic",
		"auth_method=client_secret_post",
		"refresh_rotated=false",
		"reason=missing_refresh_token",
		"reason=client_authentication_failed",
		"reason=client_id_mismatch",
		"reason=refresh_token_expired",
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("logs missing %q;\nlogs:\n%s", want, logs)
		}
	}
	for _, forbidden := range []string{
		code,
		verifier,
		"pw-gemini-secret",
		geminiSecret,
		otherSecret,
		"cbs_wrong_secret",
		tok1.AccessToken,
		tok1.RefreshToken,
		ref1.AccessToken,
		ref2.AccessToken,
	} {
		if forbidden != "" && strings.Contains(logs, forbidden) {
			t.Fatalf("secret leaked into logs: matched forbidden value of length %d", len(forbidden))
		}
	}
}
