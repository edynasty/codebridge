package authserver

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// ── key and store persistence ────────────────────────────────────────────

func (s *Server) loadKey() error {
	b, err := os.ReadFile(s.cfg.KeyPath)
	if err == nil {
		block, _ := pem.Decode(b)
		if block == nil {
			return errors.New("authserver key file is not PEM")
		}
		key, parseErr := x509.ParsePKCS1PrivateKey(block.Bytes)
		if parseErr != nil {
			return fmt.Errorf("parse authserver key: %w", parseErr)
		}
		s.keys = key
	} else if errors.Is(err, os.ErrNotExist) {
		key, genErr := rsa.GenerateKey(rand.Reader, 2048)
		if genErr != nil {
			return genErr
		}
		b = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
		if dir := filepath.Dir(s.cfg.KeyPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return fmt.Errorf("create authserver key dir: %w", err)
			}
		}
		if err := os.WriteFile(s.cfg.KeyPath, b, 0o600); err != nil {
			return fmt.Errorf("persist authserver key: %w", err)
		}
		s.keys = key
	} else {
		return fmt.Errorf("read authserver key: %w", err)
	}
	// Stable kid derived from the public modulus so JWKS and JWTs stay
	// aligned across restarts.
	kidSum := base64.RawURLEncoding.EncodeToString(s.keys.PublicKey.N.Bytes())
	if len(kidSum) > 10 {
		kidSum = kidSum[:10]
	}
	s.kid = "cb-" + kidSum
	return nil
}

func (s *Server) loadStore() error {
	if strings.TrimSpace(s.cfg.StorePath) == "" {
		return nil
	}
	b, err := os.ReadFile(s.cfg.StorePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read authserver store: %w", err)
	}
	var p persisted
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf("decode authserver store: %w", err)
	}
	if p.DCRClients != nil {
		s.dcrClients = p.DCRClients
	}
	if p.StaticClients != nil {
		s.staticClients = p.StaticClients
	}
	if p.Refresh != nil {
		s.refresh = p.Refresh
	}
	s.prune()
	return nil
}

func (s *Server) persist() {
	if strings.TrimSpace(s.cfg.StorePath) == "" {
		return
	}
	// Serialize snapshot + write + rename so concurrent refreshes never
	// collide on the temporary file or overwrite newer state with older state.
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.Lock()
	p := persisted{
		DCRClients:    make(map[string]dcrClient, len(s.dcrClients)),
		StaticClients: make(map[string]staticClient, len(s.staticClients)),
		Refresh:       make(map[string]refreshGrant, len(s.refresh)),
	}
	for k, v := range s.dcrClients {
		p.DCRClients[k] = v
	}
	for k, v := range s.staticClients {
		p.StaticClients[k] = v
	}
	for k, v := range s.refresh {
		p.Refresh[k] = v
	}
	s.mu.Unlock()
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	if dir := filepath.Dir(s.cfg.StorePath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	tmp := s.cfg.StorePath + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.cfg.StorePath)
	}
}

func (s *Server) prune() {
	now := s.now()
	for id, rt := range s.refresh {
		if rt.ExpiresAt.Before(now) {
			delete(s.refresh, id)
		}
	}
	for id, sess := range s.sessions {
		if sess.ExpiresAt.Before(now) {
			delete(s.sessions, id)
		}
	}
}

// ── sessions and login UI ─────────────────────────────────────────────────

func (s *Server) sessionSubject(r *http.Request) string {
	c, err := r.Cookie("codebridge_as_session")
	if err != nil || c.Value == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[c.Value]
	if !ok || sess.ExpiresAt.Before(s.now()) {
		return ""
	}
	return sess.Subject
}

func preferZH(r *http.Request) bool {
	if r == nil {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept-Language")), "zh")
}

// renderLogin emits the password form, preserving the original query so the
// POST can complete the authorization flow.
func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, q url.Values, errMsg ...string) {
	msg := ""
	if len(errMsg) > 0 {
		msg = errMsg[0]
	}
	zh := preferZH(r)
	htmlLang := "en"
	titleSuffix := "Sign In"
	headingSuffix := "Authorize"
	subtitle := "Sign in to allow this MCP client to access your " + htmlEscape(s.cfg.BrandName)
	userPlaceholder := "Username"
	passPlaceholder := "Password"
	submitLabel := "Sign In &amp; Authorize"
	if zh {
		htmlLang = "zh-CN"
		titleSuffix = "登录"
		headingSuffix = "授权"
		subtitle = "登录以允许该 MCP 客户端访问你的 " + htmlEscape(s.cfg.BrandName)
		userPlaceholder = "用户名"
		passPlaceholder = "密码"
		submitLabel = "登录并授权"
	}
	brand := htmlEscape(s.cfg.BrandName)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html><html lang="`+htmlLang+`"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>`+brand+` `+titleSuffix+`</title>
<style>
body{margin:0;background:#f7f8f8;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC",sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh}
.card{background:#fff;border:1px solid rgba(16,18,27,.11);border-radius:12px;padding:32px;width:320px;box-shadow:0 1px 3px rgba(16,18,27,.08)}
h1{font-size:15px;margin:0 0 4px}
p{color:#6b7280;font-size:12.5px;margin:0 0 18px}
input{width:100%;box-sizing:border-box;border:1px solid rgba(16,18,27,.16);border-radius:6px;padding:9px 11px;font-size:13px;margin-bottom:12px;background:#fff}
input:focus{outline:none;border-color:#4d58c4;box-shadow:0 0 0 3px rgba(77,88,196,.14)}
button{width:100%;background:#4d58c4;color:#fff;border:none;border-radius:6px;padding:10px;font-size:13px;font-weight:600;cursor:pointer}
.err{color:#dc2626;font-size:12px;margin:-6px 0 12px}
</style></head><body><div class="card">
<h1>`+brand+` `+headingSuffix+`</h1><p>`+subtitle+`</p>
`+(func() string {
		if msg != "" {
			return `<div class="err">` + htmlEscape(msg) + `</div>`
		}
		return ""
	}())+`
<form method="POST">
`+hiddenFields(q)+`
<input name="username" placeholder="`+userPlaceholder+`" autocomplete="username" required autofocus>
<input name="password" type="password" placeholder="`+passPlaceholder+`" autocomplete="current-password" required>
<button type="submit">`+submitLabel+`</button>
</form></div></body></html>`)
}

func hiddenFields(q url.Values) string {
	var b strings.Builder
	for _, k := range []string{"response_type", "client_id", "redirect_uri", "code_challenge", "code_challenge_method", "resource", "scope", "state"} {
		if v := q.Get(k); v != "" {
			fmt.Fprintf(&b, `<input type="hidden" name="%s" value="%s">`, k, htmlEscape(v))
		}
	}
	return b.String()
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;")
	return r.Replace(s)
}

func bcryptCompare(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// ── authorization code issuance ──────────────────────────────────────────

func (s *Server) issueCode(w http.ResponseWriter, r *http.Request, form url.Values, subject string) {
	req, err := s.validateAuthorizeRequest(form)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	scopes := strings.Fields(form.Get("scope"))
	if len(scopes) == 0 && len(s.cfg.ScopesSupported) > 0 {
		scopes = []string{s.cfg.ScopesSupported[0]}
	}
	s.mu.Lock()
	code := randomToken(32)
	s.codes[code] = authCode{
		ClientID: req.ClientID, RedirectURI: req.RedirectURI,
		Resource: req.Resource, Scopes: scopes, Subject: subject,
		CodeChallenge: req.CodeChallenge, ExpiresAt: s.now().Add(authCodeTTL),
	}
	// One-time codes: drop expired entries in the same pass.
	for c, v := range s.codes {
		if v.ExpiresAt.Before(s.now()) {
			delete(s.codes, c)
		}
	}
	s.mu.Unlock()

	redirect, _ := url.Parse(req.RedirectURI)
	qs := redirect.Query()
	qs.Set("code", code)
	if req.State != "" {
		qs.Set("state", req.State)
	}
	// RFC 9207 issuer identification; ChatGPT and modern MCP clients require this.
	if iss := s.currentIssuer(); iss != "" {
		qs.Set("iss", iss)
	}
	redirect.RawQuery = qs.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}
