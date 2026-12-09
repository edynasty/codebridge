package runtime

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ExecutionMode is product configuration. It never bypasses a deny rule,
// native trust, macOS TCC, secret.read, or a provider sandbox.
type ExecutionMode string

const (
	ExecutionModeInteractive          ExecutionMode = "interactive"
	ExecutionModeTrustedUnattended    ExecutionMode = "trusted_unattended"
	ExecutionModeRestrictedUnattended ExecutionMode = "restricted_unattended"
)

type TrustedExecutionPolicy struct {
	ID                     string        `json:"policy_id"`
	CallerClass            CallerClass   `json:"caller_class"`
	PrincipalID            string        `json:"principal_id"`
	PrincipalLabel         string        `json:"principal_label"`
	Mode                   ExecutionMode `json:"mode"`
	ProjectIDs             []string      `json:"project_ids"`
	FileAccess             string        `json:"file_access"`
	ShellEnabled           bool          `json:"shell_enabled"`
	ShellNetwork           bool          `json:"shell_network"`
	AgentEnabled           bool          `json:"agent_enabled"`
	AgentProviders         []string      `json:"agent_providers"`
	AgentModels            []string      `json:"agent_models"`
	AgentAutonomy          string        `json:"agent_autonomy"`
	AgentMaxTimeoutSeconds int           `json:"agent_max_timeout_seconds"`
	AgentMaxConcurrent     int           `json:"agent_max_concurrent"`
	BrowserEnabled         bool          `json:"browser_enabled"`
	BrowserEphemeral       bool          `json:"browser_ephemeral"`
	BrowserSites           []string      `json:"browser_sites"`
	BrowserProfileIDs      []string      `json:"browser_profile_ids"`
	ComputerObserve        bool          `json:"computer_observe"`
	ComputerInput          bool          `json:"computer_input"`
	ExpiresAt              time.Time     `json:"expires_at,omitempty"`
	Revision               int64         `json:"revision"`
	CreatedAt              time.Time     `json:"created_at"`
	UpdatedAt              time.Time     `json:"updated_at"`
	RevokedAt              time.Time     `json:"revoked_at,omitempty"`
	RevokeReason           string        `json:"revoke_reason,omitempty"`
}

func newTrustedExecutionPolicyID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: trusted execution policy id: %w", err)
	}
	return "tep_" + hex.EncodeToString(buf[:]), nil
}

func canonicalBoundedSet(values []string, max, maxBytes int, validate func(string) bool) ([]string, error) {
	if len(values) > max {
		return nil, errors.New("runtime: trusted execution set too large")
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > maxBytes || strings.ContainsRune(value, 0) || !validate(value) {
			return nil, errors.New("runtime: invalid trusted execution value")
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out, nil
}

func canonicalPolicySite(site string) bool {
	u, err := url.Parse(site)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || u.Port() == "" {
		return false
	}
	return u.Path == "" && u.RawPath == "" && u.RawQuery == "" && u.Fragment == "" && u.String() == site
}

func validateTrustedExecutionPolicy(p TrustedExecutionPolicy) (TrustedExecutionPolicy, error) {
	if p.CallerClass != CallerRemoteAI && p.CallerClass != CallerLocalMCP {
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution caller class")
	}
	p.PrincipalID = strings.TrimSpace(p.PrincipalID)
	p.PrincipalLabel = strings.TrimSpace(p.PrincipalLabel)
	if p.PrincipalID == "" || len(p.PrincipalID) > 512 || len(p.PrincipalLabel) > 512 {
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution principal")
	}
	switch p.Mode {
	case ExecutionModeInteractive, ExecutionModeTrustedUnattended, ExecutionModeRestrictedUnattended:
	default:
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution mode")
	}
	var err error
	p.ProjectIDs, err = canonicalBoundedSet(p.ProjectIDs, 64, 128, func(v string) bool { return checkID(v, idProject) == nil })
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	switch p.FileAccess {
	case "none", "read_only", "workspace_write":
	default:
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution file access")
	}
	if p.AgentAutonomy != "read-only" && p.AgentAutonomy != "workspace-write" {
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution autonomy")
	}
	if p.AgentMaxTimeoutSeconds < 1 || p.AgentMaxTimeoutSeconds > 86400 || p.AgentMaxConcurrent < 1 || p.AgentMaxConcurrent > 8 {
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution agent limit")
	}
	p.AgentProviders, err = canonicalBoundedSet(p.AgentProviders, 16, 128, func(string) bool { return true })
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	p.AgentModels, err = canonicalBoundedSet(p.AgentModels, 32, 256, func(string) bool { return true })
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	p.BrowserSites, err = canonicalBoundedSet(p.BrowserSites, 128, 512, canonicalPolicySite)
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	p.BrowserProfileIDs, err = canonicalBoundedSet(p.BrowserProfileIDs, 64, 36, func(v string) bool {
		if !strings.HasPrefix(v, "bpr_") || len(v) != 36 {
			return false
		}
		_, err := hex.DecodeString(strings.TrimPrefix(v, "bpr_"))
		return err == nil
	})
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	if p.ComputerInput && !p.ComputerObserve {
		return TrustedExecutionPolicy{}, errors.New("runtime: Computer input requires observe")
	}
	if p.Mode == ExecutionModeRestrictedUnattended && (p.FileAccess == "workspace_write" || p.ShellEnabled || p.AgentAutonomy != "read-only" || p.ComputerInput) {
		return TrustedExecutionPolicy{}, errors.New("runtime: restricted unattended policy is not read-only")
	}
	if p.Mode != ExecutionModeInteractive && (len(p.ProjectIDs) == 0 || p.FileAccess == "none") {
		return TrustedExecutionPolicy{}, errors.New("runtime: unattended policy requires Project file access")
	}
	if p.AgentEnabled && len(p.AgentProviders) == 0 {
		return TrustedExecutionPolicy{}, errors.New("runtime: unattended Agent requires a Provider")
	}
	if p.ShellEnabled && p.FileAccess != "workspace_write" {
		return TrustedExecutionPolicy{}, errors.New("runtime: unattended Shell requires workspace-write files")
	}
	return p, nil
}

func marshalStrings(values []string) string {
	data, _ := json.Marshal(values)
	return string(data)
}

func scanTrustedExecutionPolicy(row rowScanner) (TrustedExecutionPolicy, error) {
	var p TrustedExecutionPolicy
	var projects, providers, models, sites, profiles string
	var shellEnabled, shellNetwork, agentEnabled, browserEnabled, browserEphemeral, observe, input bool
	var expires, created, updated, revoked int64
	if err := row.Scan(&p.ID, &p.CallerClass, &p.PrincipalID, &p.PrincipalLabel, &p.Mode,
		&projects, &p.FileAccess, &shellEnabled, &shellNetwork, &agentEnabled, &providers, &models,
		&p.AgentAutonomy, &p.AgentMaxTimeoutSeconds, &p.AgentMaxConcurrent, &browserEnabled,
		&browserEphemeral, &sites, &profiles, &observe, &input, &expires, &p.Revision,
		&created, &updated, &revoked, &p.RevokeReason); err != nil {
		return TrustedExecutionPolicy{}, err
	}
	for raw, dst := range map[string]*[]string{projects: &p.ProjectIDs, providers: &p.AgentProviders, models: &p.AgentModels, sites: &p.BrowserSites, profiles: &p.BrowserProfileIDs} {
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			return TrustedExecutionPolicy{}, errors.New("runtime: corrupt trusted execution policy")
		}
	}
	p.ShellEnabled, p.ShellNetwork, p.AgentEnabled = shellEnabled, shellNetwork, agentEnabled
	p.BrowserEnabled, p.BrowserEphemeral = browserEnabled, browserEphemeral
	p.ComputerObserve, p.ComputerInput = observe, input
	p.ExpiresAt, p.CreatedAt, p.UpdatedAt, p.RevokedAt = timeFromMS(expires), timeFromMS(created), timeFromMS(updated), timeFromMS(revoked)
	return p, nil
}

const trustedExecutionColumns = `id,caller_class,principal_id,principal_label,mode,project_ids_json,file_access,
 shell_enabled,shell_network,agent_enabled,agent_providers_json,agent_models_json,agent_autonomy,
 agent_max_timeout_seconds,agent_max_concurrent,browser_enabled,browser_ephemeral,browser_sites_json,
 browser_profile_ids_json,computer_observe,computer_input,expires_ms,revision,created_ms,updated_ms,revoked_ms,revoke_reason`

func (s *Store) TrustedExecutionPolicy(class CallerClass, principalID string, at time.Time) (*TrustedExecutionPolicy, error) {
	p, err := scanTrustedExecutionPolicy(s.db.QueryRow(`SELECT `+trustedExecutionColumns+` FROM trusted_execution_policies
		WHERE caller_class=? AND principal_id=? AND revoked_ms=0 AND (expires_ms=0 OR expires_ms>?)`, class, principalID, ms(at)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: read trusted execution policy: %w", err)
	}
	return &p, nil
}

func putTrustedExecutionPolicyTx(tx *Tx, p TrustedExecutionPolicy, now time.Time) (TrustedExecutionPolicy, error) {
	existing, getErr := scanTrustedExecutionPolicy(tx.tx.QueryRow(`SELECT `+trustedExecutionColumns+` FROM trusted_execution_policies WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, p.CallerClass, p.PrincipalID))
	if getErr == nil {
		p.ID, p.CreatedAt, p.Revision = existing.ID, existing.CreatedAt, existing.Revision+1
	} else if errors.Is(getErr, sql.ErrNoRows) {
		var err error
		p.ID, err = newTrustedExecutionPolicyID()
		if err != nil {
			return TrustedExecutionPolicy{}, err
		}
		p.CreatedAt, p.Revision = now, 1
	} else {
		return TrustedExecutionPolicy{}, getErr
	}
	p.UpdatedAt = now
	_, err := tx.tx.Exec(`INSERT INTO trusted_execution_policies (`+trustedExecutionColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET principal_label=excluded.principal_label,mode=excluded.mode,
		project_ids_json=excluded.project_ids_json,file_access=excluded.file_access,shell_enabled=excluded.shell_enabled,
		shell_network=excluded.shell_network,agent_enabled=excluded.agent_enabled,agent_providers_json=excluded.agent_providers_json,
		agent_models_json=excluded.agent_models_json,agent_autonomy=excluded.agent_autonomy,
		agent_max_timeout_seconds=excluded.agent_max_timeout_seconds,agent_max_concurrent=excluded.agent_max_concurrent,
		browser_enabled=excluded.browser_enabled,browser_ephemeral=excluded.browser_ephemeral,browser_sites_json=excluded.browser_sites_json,
		browser_profile_ids_json=excluded.browser_profile_ids_json,computer_observe=excluded.computer_observe,
		computer_input=excluded.computer_input,expires_ms=excluded.expires_ms,revision=excluded.revision,
		updated_ms=excluded.updated_ms,revoked_ms=0,revoke_reason=''`,
		p.ID, p.CallerClass, p.PrincipalID, p.PrincipalLabel, p.Mode, marshalStrings(p.ProjectIDs), p.FileAccess,
		p.ShellEnabled, p.ShellNetwork, p.AgentEnabled, marshalStrings(p.AgentProviders), marshalStrings(p.AgentModels),
		p.AgentAutonomy, p.AgentMaxTimeoutSeconds, p.AgentMaxConcurrent, p.BrowserEnabled, p.BrowserEphemeral,
		marshalStrings(p.BrowserSites), marshalStrings(p.BrowserProfileIDs), p.ComputerObserve, p.ComputerInput,
		ms(p.ExpiresAt), p.Revision, ms(p.CreatedAt), ms(p.UpdatedAt), 0, "")
	if err != nil {
		return TrustedExecutionPolicy{}, fmt.Errorf("runtime: put trusted execution policy: %w", err)
	}
	payload, _ := json.Marshal(map[string]any{"policy_id": p.ID, "principal_id": p.PrincipalID, "mode": p.Mode, "revision": p.Revision})
	if _, err = tx.AppendEvent(Event{Stream: StreamSystem, Source: SourcePolicy, Kind: "trusted_execution.policy.updated", At: now, Payload: string(payload)}); err != nil {
		return TrustedExecutionPolicy{}, err
	}
	return p, nil
}

func (s *Store) PutTrustedExecutionPolicy(p TrustedExecutionPolicy) (TrustedExecutionPolicy, error) {
	validated, err := validateTrustedExecutionPolicy(p)
	if err != nil {
		return TrustedExecutionPolicy{}, err
	}
	var out TrustedExecutionPolicy
	err = s.Update(func(tx *Tx) error {
		var putErr error
		out, putErr = putTrustedExecutionPolicyTx(tx, validated, s.now().UTC())
		return putErr
	})
	return out, err
}

func (s *Store) RevokeTrustedExecutionPolicy(class CallerClass, principalID, reason string) (TrustedExecutionPolicy, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 128 {
		return TrustedExecutionPolicy{}, errors.New("runtime: invalid trusted execution revocation")
	}
	var out TrustedExecutionPolicy
	err := s.Update(func(tx *Tx) error {
		p, err := scanTrustedExecutionPolicy(tx.tx.QueryRow(`SELECT `+trustedExecutionColumns+` FROM trusted_execution_policies WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if _, err := tx.tx.Exec(`UPDATE trusted_execution_policies SET revoked_ms=?,revoke_reason=?,updated_ms=? WHERE id=? AND revoked_ms=0`, ms(now), reason, ms(now), p.ID); err != nil {
			return err
		}
		p.RevokedAt, p.RevokeReason, p.UpdatedAt = now, reason, now
		out = p
		payload, _ := json.Marshal(map[string]any{"policy_id": p.ID, "principal_id": p.PrincipalID, "reason": reason})
		_, err = tx.AppendEvent(Event{Stream: StreamSystem, Source: SourcePolicy, Kind: "trusted_execution.policy.revoked", At: now, Payload: string(payload)})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return TrustedExecutionPolicy{}, ErrNotFound
	}
	return out, err
}

func (s *Store) ActiveAgentRunCount(class CallerClass, principalID string) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM runs r JOIN sessions s ON s.id=r.session_id
		WHERE s.caller_class=? AND s.principal_id=? AND r.status IN ('queued','running')`, class, principalID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("runtime: count active trusted execution runs: %w", err)
	}
	return count, nil
}

// Derived grants share their policy replacement timestamp. Independently
// granted legacy authority has no such policy and keeps its original lifetime.
func (s *Store) trustedGrantExpired(class CallerClass, principalID string, createdAt time.Time) (bool, error) {
	var expired bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM trusted_execution_policies
		WHERE caller_class=? AND principal_id=? AND revoked_ms=0 AND updated_ms=?
		AND expires_ms>0 AND expires_ms<=?)`, class, principalID, ms(createdAt), ms(s.now().UTC())).Scan(&expired)
	return expired, err
}
