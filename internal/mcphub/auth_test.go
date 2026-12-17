package mcphub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/authserver"
	"golang.org/x/crypto/bcrypt"
)

func TestAccountResolverModesFailClosed(t *testing.T) {
	// single_user maps only explicitly allowed subjects to "default" and rejects everyone else.
	single := &AccountResolver{
		Mode:            AccountModeSingleUser,
		AllowedSubjects: map[string]bool{"owner": true},
	}
	acct, err := single.Resolve("owner")
	if err != nil || acct != "default" {
		t.Fatalf("single_user owner = (%q, %v), want (default, nil)", acct, err)
	}
	if _, err := single.Resolve("intruder"); err == nil {
		t.Fatal("single_user must reject unlisted subject")
	}
	// Empty AllowedSubjects in single_user fails closed.
	emptySingle := &AccountResolver{Mode: AccountModeSingleUser}
	if _, err := emptySingle.Resolve("owner"); err == nil {
		t.Fatal("single_user with empty AllowedSubjects must fail closed")
	}

	// multi_account maps unmapped subjects to themselves (never silently to "default").
	multi := &AccountResolver{
		Mode:       AccountModeMultiAccount,
		SubjectMap: map[string]string{"alice-oidc": "team-a"},
	}
	if got, err := multi.Resolve("alice-oidc"); err != nil || got != "team-a" {
		t.Fatalf("multi mapped = (%q, %v), want (team-a, nil)", got, err)
	}
	if got, err := multi.Resolve("bob"); err != nil || got != "bob" {
		t.Fatalf("multi unmapped = (%q, %v), want (bob, nil)", got, err)
	}
}

func TestAuthenticatorBearerOAuthAndRFC9728Metadata(t *testing.T) {
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("pw123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	as, err := authserver.New(authserver.Config{
		Issuer:    "https://hub.example.com",
		Resource:  "https://hub.example.com/mcp",
		Users:     map[string]string{"alice": string(hash)},
		KeyPath:   filepath.Join(dir, "as.pem"),
		StorePath: filepath.Join(dir, "as.json"),
	})
	if err != nil {
		t.Fatalf("authserver.New: %v", err)
	}
	tokens, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	localTok, _, err := tokens.CreateToken(CreateTokenRequest{
		Label:        "local",
		AccountID:    "default",
		ScopeChannel: ScopeChannelLocalMCP,
	})
	if err != nil {
		t.Fatal(err)
	}
	remoteTok, _, err := tokens.CreateToken(CreateTokenRequest{
		Label:         "remote",
		AccountID:     "alice",
		ScopeChannel:  ScopeChannelRemoteAI,
		AllowComputer: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	auth, err := NewAuthenticator(AuthConfig{
		Mode:         AuthModeBoth,
		PublicURL:    "https://hub.example.com",
		EmbeddedMode: true,
		Tokens:       tokens,
		EmbeddedAS:   as,
		AccountMode:  AccountModeSingleUser,
	})
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}

	// Unauthenticated request gets 401 + WWW-Authenticate with RFC 9728 resource_metadata.
	reqNoAuth := httptest.NewRequest(http.MethodPost, "https://hub.example.com/mcp", nil)
	rec := httptest.NewRecorder()
	if _, ok := auth.AuthenticateRequest(rec, reqNoAuth, "/mcp"); ok {
		t.Fatal("unauthenticated request must be rejected")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	www := rec.Header().Get("WWW-Authenticate")
	if !strings.Contains(www, `resource_metadata="https://hub.example.com/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("unexpected WWW-Authenticate header: %q", www)
	}

	// local_mcp token accepted from loopback without forwarding headers.
	reqLocal := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/mcp", nil)
	reqLocal.RemoteAddr = "127.0.0.1:54321"
	reqLocal.Header.Set("Authorization", "Bearer "+localTok)
	rec = httptest.NewRecorder()
	id, ok := auth.AuthenticateRequest(rec, reqLocal, "/mcp")
	if !ok || id.ScopeChannel != ScopeChannelLocalMCP || id.AccountID != "default" {
		t.Fatalf("local_mcp loopback auth failed: id=%+v ok=%v code=%d", id, ok, rec.Code)
	}

	// local_mcp token REJECTED when coming from remote peer or reverse proxy (X-Forwarded-For).
	reqRemotePeer := httptest.NewRequest(http.MethodPost, "https://hub.example.com/mcp", nil)
	reqRemotePeer.RemoteAddr = "203.0.113.10:4444"
	reqRemotePeer.Header.Set("Authorization", "Bearer "+localTok)
	rec = httptest.NewRecorder()
	if _, ok := auth.AuthenticateRequest(rec, reqRemotePeer, "/mcp"); ok {
		t.Fatal("local_mcp token must be rejected for non-loopback peer")
	}

	reqProxied := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/mcp", nil)
	reqProxied.RemoteAddr = "127.0.0.1:54321"
	reqProxied.Header.Set("X-Forwarded-For", "203.0.113.10")
	reqProxied.Header.Set("Authorization", "Bearer "+localTok)
	rec = httptest.NewRecorder()
	if _, ok := auth.AuthenticateRequest(rec, reqProxied, "/mcp"); ok {
		t.Fatal("local_mcp token must be rejected when X-Forwarded-For is present")
	}

	// remote_ai token accepted via X-API-Key as well.
	reqAPIKey := httptest.NewRequest(http.MethodPost, "https://hub.example.com/mcp", nil)
	reqAPIKey.RemoteAddr = "203.0.113.10:4444"
	reqAPIKey.Header.Set("X-API-Key", remoteTok)
	rec = httptest.NewRecorder()
	id, ok = auth.AuthenticateRequest(rec, reqAPIKey, "/mcp")
	if !ok || id.ScopeChannel != ScopeChannelRemoteAI || id.AccountID != "alice" || !id.AllowComputer {
		t.Fatalf("remote X-API-Key auth failed: id=%+v ok=%v", id, ok)
	}

	// Mint real OAuth 2.1 JWT via EmbeddedAS and authenticate against /mcp.
	jwtTok := mintTestOAuthToken(t, as, "alice", "pw123", "https://hub.example.com/mcp")
	reqOAuth := httptest.NewRequest(http.MethodPost, "https://hub.example.com/mcp", nil)
	reqOAuth.RemoteAddr = "203.0.113.10:4444"
	reqOAuth.Header.Set("Authorization", "Bearer "+jwtTok)
	rec = httptest.NewRecorder()
	id, ok = auth.AuthenticateRequest(rec, reqOAuth, "/mcp")
	if !ok || id.Kind != "oauth" || id.ScopeChannel != ScopeChannelRemoteAI || id.AccountID != "default" {
		t.Fatalf("OAuth auth failed: id=%+v ok=%v code=%d", id, ok, rec.Code)
	}

	// RFC 9728 Protected Resource Metadata endpoints.
	for _, tc := range []struct {
		path         string
		wantResource string
	}{
		{"/.well-known/oauth-protected-resource", "https://hub.example.com"},
		{"/.well-known/oauth-protected-resource/mcp", "https://hub.example.com/mcp"},
		{"/.well-known/oauth-protected-resource/hosts/macbook-pro/mcp", "https://hub.example.com/hosts/macbook-pro/mcp"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "https://hub.example.com"+tc.path, nil)
		auth.ProtectedResourceMetadataHandler()(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", tc.path, rec.Code)
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("decode %s: %v", tc.path, err)
		}
		if doc["resource"] != tc.wantResource {
			t.Fatalf("%s resource = %v, want %q", tc.path, doc["resource"], tc.wantResource)
		}
	}

	// Context helper round-trip.
	ctx := WithAuthIdentity(context.Background(), id)
	got, ok := AuthIdentityFromContext(ctx)
	if !ok || got.Subject != "alice" {
		t.Fatalf("context round-trip failed: %+v %v", got, ok)
	}
}

func mintTestOAuthToken(t *testing.T, as *authserver.Server, user, pass, resource string) string {
	t.Helper()
	regRec := httptest.NewRecorder()
	as.Register()(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1/cb"]}`)))
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)

	verifier := "test-pkce-verifier-0123456789abcdef"
	challenge := testPKCES256(verifier)
	form := url.Values{
		"client_id":             {reg.ClientID},
		"redirect_uri":          {"http://127.0.0.1:9999/cb"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"resource":              {resource},
		"username":              {user},
		"password":              {pass},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(form.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	as.Authorize()(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("authorize status = %d: %s", authRec.Code, authRec.Body.String())
	}
	loc, _ := url.Parse(authRec.Header().Get("Location"))
	code := loc.Query().Get("code")

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {verifier},
		"client_id":     {reg.ClientID},
		"redirect_uri":  {"http://127.0.0.1:9999/cb"},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	as.Token()(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token status = %d: %s", tokRec.Code, tokRec.Body.String())
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &out)
	return out.AccessToken
}

func TestDynamicPublicURLOAuthDiscoveryAndAudience(t *testing.T) {
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("pw-dyn"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	liveURL := ""
	dyn := func() string { return liveURL }
	as, err := authserver.New(authserver.Config{
		IssuerFunc: dyn,
		Users:      map[string]string{"admin": string(hash)},
		KeyPath:    filepath.Join(dir, "as.pem"),
		StorePath:  filepath.Join(dir, "as.json"),
	})
	if err != nil {
		t.Fatalf("authserver.New: %v", err)
	}
	tokens, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := NewAuthenticator(AuthConfig{
		Mode:             AuthModeBoth,
		DynamicPublicURL: dyn,
		EmbeddedMode:     true,
		Tokens:           tokens,
		EmbeddedAS:       as,
	})
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}

	// Before tunnel is ready, RFC 9728 returns 503 cleanly.
	rec503 := httptest.NewRecorder()
	auth.ProtectedResourceMetadataHandler()(rec503, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("metadata before dynamic URL = %d, want 503", rec503.Code)
	}

	// Simulate Cloudflare Quick Tunnel becoming active.
	liveURL = "https://steady-wave.trycloudflare.com"

	// Unauthenticated /mcp returns 401 with dynamic HTTPS resource_metadata.
	reqNoAuth := httptest.NewRequest(http.MethodPost, "http://steady-wave.trycloudflare.com/mcp", nil)
	reqNoAuth.Host = "steady-wave.trycloudflare.com"
	rec401 := httptest.NewRecorder()
	if _, ok := auth.AuthenticateRequest(rec401, reqNoAuth, "/mcp"); ok {
		t.Fatal("expected 401")
	}
	www := rec401.Header().Get("WWW-Authenticate")
	if !strings.Contains(www, `resource_metadata="https://steady-wave.trycloudflare.com/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("unexpected WWW-Authenticate: %q", www)
	}

	// RFC 9728 metadata reflects live dynamic URL + resource_name + CORS.
	recMeta := httptest.NewRecorder()
	auth.ProtectedResourceMetadataHandler()(recMeta, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	if recMeta.Code != http.StatusOK {
		t.Fatalf("metadata status = %d: %s", recMeta.Code, recMeta.Body.String())
	}
	if recMeta.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing CORS header on protected resource metadata")
	}
	var prm map[string]any
	_ = json.Unmarshal(recMeta.Body.Bytes(), &prm)
	if prm["resource"] != "https://steady-wave.trycloudflare.com/mcp" || prm["resource_name"] != "CodeBridge" {
		t.Fatalf("unexpected PRM: %+v", prm)
	}

	// Mint token with default resource (issuer root) and verify accepted on /mcp!
	jwtTok := mintTestOAuthToken(t, as, "admin", "pw-dyn", "")
	reqAuth := httptest.NewRequest(http.MethodPost, "http://steady-wave.trycloudflare.com/mcp", nil)
	reqAuth.Host = "steady-wave.trycloudflare.com"
	reqAuth.Header.Set("Authorization", "Bearer "+jwtTok)
	recOK := httptest.NewRecorder()
	id, ok := auth.AuthenticateRequest(recOK, reqAuth, "/mcp")
	if !ok || id.Kind != "oauth" || id.AccountID != "default" {
		t.Fatalf("dynamic OAuth auth failed: id=%+v ok=%v code=%d", id, ok, recOK.Code)
	}
}
