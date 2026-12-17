package mcphub

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
)

// ValidateAdminListenAddr enforces that the Hub Admin HTTP API can ONLY bind
// to loopback interfaces (127.0.0.1, ::1, localhost).
func ValidateAdminListenAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return errors.New("admin listen address is required")
	}
	if !IsLoopbackListenAddr(addr) {
		return fmt.Errorf("admin listen address %q must be loopback-only (127.0.0.1, ::1, or localhost)", addr)
	}
	return nil
}

// LoadOrCreateAdminToken reads an admin bearer token from path or creates a
// new high-entropy 0600 file if it does not yet exist.
func LoadOrCreateAdminToken(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("admin token file path is required")
	}
	if b, err := os.ReadFile(path); err == nil {
		if tok := strings.TrimSpace(string(b)); tok != "" {
			return tok, nil
		}
		return "", fmt.Errorf("admin token file %s is empty", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	tok, err := randomPrefixedSecret("cba_", 32)
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return tok, nil
}

// AdminConfig configures the loopback-only Hub Admin API.
type AdminConfig struct {
	AdminToken      string
	HubID           string
	HubName         string
	Version         string
	AuthMode        AuthMode
	PublicURL       string
	Stateless       bool
	SchemaProfile   compat.SchemaProfile
	OAuthConfigured bool
	Registry        *HostRegistry
	AuthStore       *authstore.Store
	Tokens          *TokenStore
	Server          *Server
	Logger          *slog.Logger
}

// DoctorReport is returned by GET /admin/v1/doctor and `codebridge-hub doctor`.
type DoctorReport struct {
	Status           string                `json:"status"`
	HubID            string                `json:"hub_id"`
	HubName          string                `json:"hub_name,omitempty"`
	Version          string                `json:"version,omitempty"`
	AuthMode         string                `json:"auth_mode"`
	PublicURL        string                `json:"public_url,omitempty"`
	Stateless        bool                  `json:"stateless"`
	SchemaProfile    string                `json:"schema_profile"`
	OAuthConfigured  bool                  `json:"oauth_configured"`
	OnlineHosts      int                   `json:"online_hosts"`
	TotalHosts       int                   `json:"total_hosts"`
	ActiveTokens     int                   `json:"active_tokens"`
	ActiveSessions   int                   `json:"active_sessions"`
	ConnectedClients []ConnectedClientInfo `json:"connected_clients,omitempty"`
}

// NewAdminHandler builds the authenticated loopback-only Hub Admin HTTP mux.
func NewAdminHandler(cfg AdminConfig) (http.Handler, error) {
	cfg.AdminToken = strings.TrimSpace(cfg.AdminToken)
	if cfg.AdminToken == "" {
		return nil, errors.New("admin handler requires non-empty AdminToken")
	}
	if cfg.AuthStore == nil && cfg.Registry != nil {
		cfg.AuthStore = cfg.Registry.AuthStore()
	}
	if cfg.HubID == "" && cfg.Registry != nil {
		cfg.HubID = cfg.Registry.HubID()
	}
	if cfg.HubName == "" && cfg.Registry != nil {
		cfg.HubName = cfg.Registry.HubName()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/admin/v1/enrollments", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
			return
		}
		if cfg.AuthStore == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "host enrollment store not configured")
			return
		}
		var req struct {
			AccountID  string `json:"account_id"`
			TTLSeconds int    `json:"ttl_seconds"`
		}
		if err := decodeAdminJSON(r, &req); err != nil {
			writeAdminError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		acct := strings.TrimSpace(req.AccountID)
		if acct == "" {
			acct = authstore.DefaultAccount
		}
		ttl := time.Duration(req.TTLSeconds) * time.Second
		if ttl <= 0 {
			ttl = 10 * time.Minute
		}
		code, expiresAt, err := cfg.AuthStore.CreateEnrollment(ttl, acct)
		if err != nil {
			writeAdminError(w, http.StatusBadRequest, "enrollment_error", err.Error())
			return
		}
		writeAdminJSON(w, http.StatusOK, map[string]any{
			"enrollment_code": code,
			"account_id":      acct,
			"expires_at":      expiresAt.UTC().Format(time.RFC3339),
			"hub_id":          cfg.HubID,
			"hub_name":        cfg.HubName,
		})
	})

	mux.HandleFunc("/admin/v1/hosts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
			return
		}
		accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
		var hosts []HostInfo
		if cfg.Registry != nil {
			hosts = cfg.Registry.ListHosts(accountID)
		} else if cfg.AuthStore != nil {
			for _, dev := range cfg.AuthStore.ListDevices() {
				if accountID != "" && dev.AccountID != accountID {
					continue
				}
				hosts = append(hosts, HostInfo{
					HostID:    dev.ID,
					Name:      dev.Name,
					AccountID: dev.AccountID,
					Online:    false,
				})
			}
		}
		if hosts == nil {
			hosts = []HostInfo{}
		}
		writeAdminJSON(w, http.StatusOK, map[string]any{
			"hub_id":   cfg.HubID,
			"hub_name": cfg.HubName,
			"hosts":    hosts,
		})
	})

	mux.HandleFunc("/admin/v1/hosts/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/admin/v1/hosts/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			writeAdminError(w, http.StatusNotFound, "not_found", "unknown host action")
			return
		}
		hostID, action := strings.TrimSpace(parts[0]), parts[1]
		switch action {
		case "revoke":
			var err error
			if cfg.Registry != nil {
				err = cfg.Registry.RevokeHost(hostID)
			} else if cfg.AuthStore != nil {
				err = cfg.AuthStore.RevokeDevice(hostID)
			} else {
				err = errors.New("host store not configured")
			}
			if err != nil {
				writeAdminError(w, http.StatusBadRequest, "revoke_failed", err.Error())
				return
			}
			writeAdminJSON(w, http.StatusOK, map[string]any{"revoked": true, "host_id": hostID})
		case "rotate":
			var (
				cred string
				err  error
			)
			if cfg.Registry != nil {
				cred, err = cfg.Registry.RotateHost(hostID)
			} else if cfg.AuthStore != nil {
				cred, err = cfg.AuthStore.RotateDevice(hostID)
			} else {
				err = errors.New("host store not configured")
			}
			if err != nil {
				writeAdminError(w, http.StatusBadRequest, "rotate_failed", err.Error())
				return
			}
			writeAdminJSON(w, http.StatusOK, map[string]any{
				"host_id":           hostID,
				"device_credential": cred,
			})
		default:
			writeAdminError(w, http.StatusNotFound, "not_found", "unknown host action")
		}
	})

	mux.HandleFunc("/admin/v1/tokens", func(w http.ResponseWriter, r *http.Request) {
		if cfg.Tokens == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "token store not configured")
			return
		}
		switch r.Method {
		case http.MethodGet:
			list := cfg.Tokens.ListTokens()
			if list == nil {
				list = []PublicTokenRecord{}
			}
			writeAdminJSON(w, http.StatusOK, map[string]any{"tokens": list})
		case http.MethodPost:
			var req struct {
				Label         string   `json:"label"`
				AccountID     string   `json:"account_id"`
				ScopeChannel  string   `json:"scope_channel"`
				AllowComputer bool     `json:"allow_computer"`
				AllowedHosts  []string `json:"allowed_hosts"`
				TTLSeconds    int      `json:"ttl_seconds"`
			}
			if err := decodeAdminJSON(r, &req); err != nil {
				writeAdminError(w, http.StatusBadRequest, "bad_request", err.Error())
				return
			}
			var expiresAt *time.Time
			if req.TTLSeconds > 0 {
				t := time.Now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
				expiresAt = &t
			}
			plain, rec, err := cfg.Tokens.CreateToken(CreateTokenRequest{
				Label:         req.Label,
				AccountID:     req.AccountID,
				ScopeChannel:  ScopeChannel(strings.TrimSpace(req.ScopeChannel)),
				AllowComputer: req.AllowComputer,
				AllowedHosts:  req.AllowedHosts,
				ExpiresAt:     expiresAt,
			})
			if err != nil {
				writeAdminError(w, http.StatusBadRequest, "token_create_failed", err.Error())
				return
			}
			writeAdminJSON(w, http.StatusOK, map[string]any{
				"token":  plain,
				"record": rec,
			})
		default:
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or POST")
		}
	})

	mux.HandleFunc("/admin/v1/tokens/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
			return
		}
		if cfg.Tokens == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "token store not configured")
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/admin/v1/tokens/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || parts[1] != "revoke" || strings.TrimSpace(parts[0]) == "" {
			writeAdminError(w, http.StatusNotFound, "not_found", "unknown token action")
			return
		}
		tokenID := strings.TrimSpace(parts[0])
		if err := cfg.Tokens.RevokeToken(tokenID); err != nil {
			writeAdminError(w, http.StatusBadRequest, "revoke_failed", err.Error())
			return
		}
		writeAdminJSON(w, http.StatusOK, map[string]any{"revoked": true, "token_id": tokenID})
	})

	mux.HandleFunc("/admin/v1/doctor", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAdminError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
			return
		}
		rep := DoctorReport{
			Status:          "ok",
			HubID:           cfg.HubID,
			HubName:         cfg.HubName,
			Version:         cfg.Version,
			AuthMode:        string(cfg.AuthMode),
			PublicURL:       cfg.PublicURL,
			Stateless:       cfg.Stateless,
			SchemaProfile:   string(cfg.SchemaProfile),
			OAuthConfigured: cfg.OAuthConfigured,
		}
		if cfg.Registry != nil {
			hosts := cfg.Registry.ListHosts("")
			rep.TotalHosts = len(hosts)
			for _, h := range hosts {
				if h.Online {
					rep.OnlineHosts++
				}
			}
		} else if cfg.AuthStore != nil {
			rep.TotalHosts = len(cfg.AuthStore.ListDevices())
		}
		if cfg.Tokens != nil {
			rep.ActiveTokens = cfg.Tokens.ActiveCount()
		}
		if cfg.Server != nil {
			rep.ActiveSessions = cfg.Server.ActiveSessions()
			clients := cfg.Server.ConnectedClients()
			if cfg.Tokens != nil && len(clients) > 0 {
				labelByID := make(map[string]string)
				for _, rec := range cfg.Tokens.ListTokens() {
					labelByID[rec.TokenID] = rec.Label
				}
				for i := range clients {
					if clients[i].TokenID != "" && clients[i].TokenLabel == "" {
						clients[i].TokenLabel = labelByID[clients[i].TokenID]
					}
				}
			}
			rep.ConnectedClients = clients
		}
		writeAdminJSON(w, http.StatusOK, rep)
	})

	expected := []byte(cfg.AdminToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := extractAdminToken(r)
		if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), expected) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="codebridge-hub-admin"`)
			writeAdminError(w, http.StatusUnauthorized, "unauthorized", "valid admin token required")
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func extractAdminToken(r *http.Request) string {
	if raw := strings.TrimSpace(r.Header.Get("X-Admin-Token")); raw != "" {
		return raw
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	return ""
}

func decodeAdminJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	limited := io.LimitReader(r.Body, 1<<20)
	b, err := io.ReadAll(limited)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	return json.Unmarshal(b, dst)
}

func writeAdminJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAdminError(w http.ResponseWriter, status int, code, msg string) {
	writeAdminJSON(w, status, map[string]any{
		"error":   code,
		"message": msg,
	})
}
