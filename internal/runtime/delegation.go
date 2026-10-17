package runtime

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxDelegateAuthorityBytes bounds the decoded logical snapshot. The existing
// schema-6 Run TEXT CHECK is stricter: even legitimate snapshots whose compact
// encoding exceeds MaxStoredDelegateAuthorityBytes fail closed, never truncate.
const MaxDelegateAuthorityBytes = 4096
const MaxStoredDelegateAuthorityBytes = 512

// DelegateAuthority is the private, immutable browser_executor admission snapshot.
// It is stored in the existing Run descriptor, never returned as a model DTO.
type DelegateAuthority struct {
	V                int             `json:"v"`
	BrowserSessionID string          `json:"browser_session_id"`
	ProfileID        string          `json:"profile_id"`
	Site             string          `json:"site"`
	Selector         string          `json:"selector"`
	CredentialIDs    []string        `json:"credential_ids,omitempty"`
	Provider         string          `json:"provider"`
	Model            string          `json:"model"`
	Thinking         string          `json:"thinking"`
	BindingRevision  string          `json:"binding_revision"`
	MaxTaskBytes     int             `json:"max_task_bytes"`
	MaxWallSeconds   int             `json:"max_wall_seconds"`
	AdmittedAt       time.Time       `json:"admitted_at"`
	Deadline         time.Time       `json:"deadline"`
	Grants           []DelegateGrant `json:"grants"`
}

// DelegateGrant pins identity and original scope, not a selector that may later
// be satisfied by an equivalent replacement grant. No credential values occur.
type DelegateGrant struct {
	ID        string     `json:"id"`
	Verb      Verb       `json:"verb"`
	Selector  string     `json:"selector"`
	Scope     GrantScope `json:"scope"`
	SessionID string     `json:"session_id"`
	ProjectID string     `json:"project_id"`
	ExpiresAt time.Time  `json:"expires_at"`
}

// delegateAuthorityWire is the private canonical schema-6 representation, not
// an Inspector DTO. Exact selectors are reconstructed from immutable fields;
// revision is the lossless base64url encoding of the binding's SHA-256 digest.
type delegateAuthorityWire struct {
	V                int                 `json:"v"`
	BrowserSessionID string              `json:"b"`
	ProfileID        string              `json:"p"`
	Site             string              `json:"s"`
	CredentialIDs    []string            `json:"c,omitempty"`
	Provider         string              `json:"e"`
	Model            string              `json:"m"`
	Thinking         string              `json:"t"`
	BindingRevision  string              `json:"r"`
	MaxTaskBytes     int                 `json:"q"`
	MaxWallSeconds   int                 `json:"w"`
	AdmittedAt       int64               `json:"a"`
	Deadline         int64               `json:"d"`
	Grants           []delegateGrantWire `json:"g"`
}

// Each fixed tuple is [id, verbcode, scopecode, session_id, project_id,
// expires_at_ms]. Verb 0 is browser.browse; 1..4 is secret.read for the exact
// credential at CredentialIDs[code-1]. Scope 1/2/3 is session/project/always.
// This retains original provenance and grant ordering without repeating the
// canonical browser selector or credential selector inside every grant.
type delegateGrantWire struct {
	ID        string
	Verb      int
	Scope     int
	SessionID string
	ProjectID string
	ExpiresAt int64
}

func (g delegateGrantWire) MarshalJSON() ([]byte, error) {
	return json.Marshal([6]any{g.ID, g.Verb, g.Scope, g.SessionID, g.ProjectID, g.ExpiresAt})
}

func (g *delegateGrantWire) UnmarshalJSON(raw []byte) error {
	var fields []json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 6 {
		return delegateDenied("invalid_grants")
	}
	for i, target := range [6]any{&g.ID, &g.Verb, &g.Scope, &g.SessionID, &g.ProjectID, &g.ExpiresAt} {
		if err := json.Unmarshal(fields[i], target); err != nil {
			return delegateDenied("invalid_grants")
		}
	}
	return nil
}

func delegateBrowseSelector(profileID, site string) string {
	selector, _ := json.Marshal(struct {
		V         int    `json:"v"`
		ProfileID string `json:"profile_id"`
		Site      string `json:"site"`
	}{1, profileID, site})
	return string(selector)
}

type delegateAuthorityError struct{ reason string }

func (e delegateAuthorityError) Error() string { return "runtime: delegate authority: " + e.reason }
func (e delegateAuthorityError) Unwrap() error { return ErrRunConflict }
func delegateDenied(reason string) error       { return delegateAuthorityError{reason} }

func delegateText(s string, max int) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, unicode.IsControl)
}

func delegateID(s, prefix string) bool {
	if !delegateText(s, 256) || !strings.HasPrefix(s, prefix) || len(s) <= len(prefix) {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func delegateTime(t time.Time, optional bool) bool {
	if t.IsZero() {
		return optional
	}
	_, offset := t.Zone()
	return t.Year() >= 1 && t.Year() <= 9999 && t.UnixMilli() > 0 && offset == 0 && t.Nanosecond()%int(time.Millisecond) == 0
}

func validateBrowseBinding(profileID, site string) error {
	if len(profileID) != 36 || !strings.HasPrefix(profileID, "bpr_") || strings.Trim(profileID[4:], "0123456789abcdef") != "" {
		return delegateDenied("invalid_binding")
	}
	u, err := url.Parse(site)
	if err != nil || len(site) > 512 || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" || strings.ToLower(u.Hostname()) != u.Hostname() || site != u.Scheme+"://"+u.Host {
		return delegateDenied("invalid_site")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != u.Port() || u.Host != net.JoinHostPort(u.Hostname(), u.Port()) || !delegateText(site, 512) {
		return delegateDenied("invalid_site")
	}
	return nil
}

func validateDelegateAuthority(a DelegateAuthority) error {
	if a.V != 2 {
		return delegateDenied("unsupported_descriptor")
	}
	if !delegateID(a.BrowserSessionID, "bws_") {
		return delegateDenied("invalid_binding")
	}
	if err := validateBrowseBinding(a.ProfileID, a.Site); err != nil {
		return err
	}
	if a.Selector != delegateBrowseSelector(a.ProfileID, a.Site) || !delegateText(a.Provider, 128) || !delegateText(a.Model, 256) || !delegateText(a.Thinking, 64) || len(a.BindingRevision) != 64 || strings.Trim(a.BindingRevision, "0123456789abcdef") != "" {
		return delegateDenied("invalid_binding")
	}
	if a.MaxTaskBytes < 1 || a.MaxTaskBytes > 4096 || a.MaxWallSeconds < 1 || a.MaxWallSeconds > 120 || !delegateTime(a.AdmittedAt, false) || !delegateTime(a.Deadline, false) || !a.Deadline.After(a.AdmittedAt) || a.Deadline.After(a.AdmittedAt.Add(time.Duration(a.MaxWallSeconds)*time.Second)) {
		return delegateDenied("invalid_budget")
	}
	if len(a.CredentialIDs) > 4 || len(a.Grants) != 1+len(a.CredentialIDs) {
		return delegateDenied("invalid_grants")
	}
	credentials := make(map[string]bool, len(a.CredentialIDs))
	for _, id := range a.CredentialIDs {
		if !delegateID(id, "sec_") || credentials[id] {
			return delegateDenied("invalid_credentials")
		}
		credentials[id] = true
	}
	ids := make(map[string]bool, len(a.Grants))
	browse := false
	for _, g := range a.Grants {
		if !delegateID(g.ID, "") || ids[g.ID] || !delegateTime(g.ExpiresAt, true) || (!g.ExpiresAt.IsZero() && (g.ExpiresAt.Before(a.Deadline) || !g.ExpiresAt.After(a.AdmittedAt))) || (g.SessionID != "" && !delegateID(g.SessionID, "ses_")) || (g.ProjectID != "" && !delegateID(g.ProjectID, "prj_")) {
			return delegateDenied("invalid_grants")
		}
		ids[g.ID] = true
		switch g.Scope {
		case ScopeSession:
			if g.SessionID == "" {
				return delegateDenied("invalid_scope")
			}
		case ScopeProject:
			if g.ProjectID == "" {
				return delegateDenied("invalid_scope")
			}
		case ScopeAlways:
		default:
			return delegateDenied("invalid_scope")
		}
		switch g.Verb {
		case VerbBrowserBrowse:
			if browse || g.Selector != a.Selector {
				return delegateDenied("invalid_grants")
			}
			browse = true
		case VerbSecretRead:
			if !credentials[g.Selector] {
				return delegateDenied("invalid_credentials")
			}
			delete(credentials, g.Selector)
		default:
			return delegateDenied("invalid_grants")
		}
	}
	if !browse || len(credentials) != 0 {
		return delegateDenied("invalid_grants")
	}
	return nil
}

// EncodeDelegateAuthority produces the sole canonical compact v2 encoding.
// UTC millisecond timestamps match Store resolution. The logical snapshot must
// fit 4096 bytes and its compact persisted representation must fit schema-6's
// 512-byte CHECK; larger valid scopes are explicitly rejected, not weakened.
func EncodeDelegateAuthority(a DelegateAuthority) (string, error) {
	a.AdmittedAt, a.Deadline = a.AdmittedAt.UTC().Truncate(time.Millisecond), a.Deadline.UTC().Truncate(time.Millisecond)
	grants := make([]DelegateGrant, len(a.Grants))
	copy(grants, a.Grants)
	a.Grants = grants
	for i := range a.Grants {
		a.Grants[i].ExpiresAt = a.Grants[i].ExpiresAt.UTC().Truncate(time.Millisecond)
	}
	if err := validateDelegateAuthority(a); err != nil {
		return "", err
	}
	logical, err := json.Marshal(a)
	if err != nil || len(logical) > MaxDelegateAuthorityBytes {
		return "", delegateDenied("oversized_descriptor")
	}
	revision, _ := hex.DecodeString(a.BindingRevision) // validated lowercase SHA-256
	w := delegateAuthorityWire{
		V: a.V, BrowserSessionID: a.BrowserSessionID, ProfileID: a.ProfileID, Site: a.Site,
		CredentialIDs: a.CredentialIDs, Provider: a.Provider, Model: a.Model, Thinking: a.Thinking,
		BindingRevision: base64.RawURLEncoding.EncodeToString(revision), MaxTaskBytes: a.MaxTaskBytes,
		MaxWallSeconds: a.MaxWallSeconds, AdmittedAt: ms(a.AdmittedAt), Deadline: ms(a.Deadline),
		Grants: make([]delegateGrantWire, len(a.Grants)),
	}
	for i, g := range a.Grants {
		code := 0
		if g.Verb == VerbSecretRead {
			for j, id := range a.CredentialIDs {
				if id == g.Selector {
					code = j + 1
					break
				}
			}
		}
		scope := 1
		if g.Scope == ScopeProject {
			scope = 2
		} else if g.Scope == ScopeAlways {
			scope = 3
		}
		w.Grants[i] = delegateGrantWire{g.ID, code, scope, g.SessionID, g.ProjectID, ms(g.ExpiresAt)}
	}
	data, err := json.Marshal(w)
	if err != nil || len(data) > MaxStoredDelegateAuthorityBytes {
		return "", delegateDenied("oversized_descriptor")
	}
	return string(data), nil
}

// ParseDelegateAuthority accepts compact canonical v2 only. Re-encoding rejects
// duplicate/unknown/missing keys, alternate tuple types and trailing data. Old
// descriptors remain inspection-unknown and cannot execute.
func ParseDelegateAuthority(raw string) (DelegateAuthority, error) {
	if len(raw) == 0 || len(raw) > MaxStoredDelegateAuthorityBytes || !utf8.ValidString(raw) {
		return DelegateAuthority{}, delegateDenied("invalid_descriptor")
	}
	var w delegateAuthorityWire
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&w) != nil {
		return DelegateAuthority{}, delegateDenied("invalid_descriptor")
	}
	var extra any
	if !errors.Is(dec.Decode(&extra), io.EOF) {
		return DelegateAuthority{}, delegateDenied("invalid_descriptor")
	}
	revision, err := base64.RawURLEncoding.Strict().DecodeString(w.BindingRevision)
	if err != nil || len(revision) != 32 {
		return DelegateAuthority{}, delegateDenied("invalid_binding")
	}
	a := DelegateAuthority{
		V: w.V, BrowserSessionID: w.BrowserSessionID, ProfileID: w.ProfileID, Site: w.Site,
		Selector: delegateBrowseSelector(w.ProfileID, w.Site), CredentialIDs: w.CredentialIDs,
		Provider: w.Provider, Model: w.Model, Thinking: w.Thinking, BindingRevision: hex.EncodeToString(revision),
		MaxTaskBytes: w.MaxTaskBytes, MaxWallSeconds: w.MaxWallSeconds, AdmittedAt: timeFromMS(w.AdmittedAt),
		Deadline: timeFromMS(w.Deadline), Grants: make([]DelegateGrant, len(w.Grants)),
	}
	for i, g := range w.Grants {
		verb, selector := VerbBrowserBrowse, a.Selector
		if g.Verb != 0 {
			if g.Verb < 1 || g.Verb > len(a.CredentialIDs) {
				return DelegateAuthority{}, delegateDenied("invalid_credentials")
			}
			verb, selector = VerbSecretRead, a.CredentialIDs[g.Verb-1]
		}
		var scope GrantScope
		switch g.Scope {
		case 1:
			scope = ScopeSession
		case 2:
			scope = ScopeProject
		case 3:
			scope = ScopeAlways
		default:
			return DelegateAuthority{}, delegateDenied("invalid_scope")
		}
		a.Grants[i] = DelegateGrant{ID: g.ID, Verb: verb, Selector: selector, Scope: scope, SessionID: g.SessionID, ProjectID: g.ProjectID, ExpiresAt: timeFromMS(g.ExpiresAt)}
	}
	canonical, err := EncodeDelegateAuthority(a)
	if err != nil {
		return DelegateAuthority{}, err
	}
	if canonical != raw {
		return DelegateAuthority{}, delegateDenied("noncanonical_descriptor")
	}
	return a, nil
}

func delegateGrantMatches(g Grant, pinned DelegateGrant) bool {
	return g.ID == pinned.ID && g.Verb == pinned.Verb && g.Selector == pinned.Selector && g.Scope == pinned.Scope && g.SessionID == pinned.SessionID && g.ProjectID == pinned.ProjectID && g.ExpiresAt.Equal(pinned.ExpiresAt) && g.RunID == "" && g.Scope != ScopeOnce && (g.Channel == ApprovalLocalUI || g.Channel == ApprovalRemoteHuman) && (g.Verb != VerbSecretRead || g.Channel == ApprovalLocalUI)
}

func checkDelegateAuthority(q querier, sessionID, projectID string, a DelegateAuthority, at time.Time) error {
	session, err := getSession(q, sessionID)
	if errors.Is(err, ErrNotFound) {
		return delegateDenied("session_unavailable")
	}
	if err != nil {
		return err
	}
	if session.Status != SessionOpen || session.ProjectID != projectID || projectID == "" {
		return delegateDenied("session_inactive")
	}
	if at.Before(a.AdmittedAt) || !at.Before(a.Deadline) {
		return delegateDenied("deadline_expired")
	}
	// Admission permission must remain denied when either the versioned role
	// selector or its legacy equivalent is denied. This is the existing exact
	// Policy selector contract, not a separate delegated authorization system.
	selector := struct {
		V         int    `json:"v"`
		ProjectID string `json:"project_id"`
		Provider  string `json:"provider"`
		Autonomy  string `json:"autonomy"`
		Role      string `json:"role,omitempty"`
	}{2, projectID, a.Provider, "browser-only", "browser_executor"}
	roleSelector, _ := json.Marshal(selector)
	selector.V, selector.Role = 1, ""
	legacySelector, _ := json.Marshal(selector)
	var admissionDenied int
	if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM policy_rules WHERE effect='deny' AND (verb=? OR verb='*') AND selector IN (?,?,'*'))`, string(VerbAgentStart), string(roleSelector), string(legacySelector)).Scan(&admissionDenied); err != nil {
		return err
	}
	if admissionDenied != 0 {
		return delegateDenied("policy_denied")
	}
	for _, pin := range a.Grants {
		g, err := getGrant(q, pin.ID)
		if errors.Is(err, ErrNotFound) {
			return delegateDenied("grant_unavailable")
		}
		if err != nil {
			return err
		}
		if !delegateGrantMatches(*g, pin) {
			return delegateDenied("grant_changed")
		}
		if !g.RevokedAt.IsZero() {
			return delegateDenied("grant_revoked")
		}
		if !g.ExpiresAt.IsZero() && !at.Before(g.ExpiresAt) {
			return delegateDenied("grant_expired")
		}
		if (g.Scope == ScopeSession && g.SessionID != sessionID) || (g.Scope == ScopeProject && g.ProjectID != projectID) {
			return delegateDenied("scope_mismatch")
		}
		var denied int
		if err := q.QueryRow(`SELECT EXISTS(SELECT 1 FROM policy_rules WHERE effect='deny' AND (verb=? OR verb='*') AND (selector=? OR selector='*'))`, string(g.Verb), g.Selector).Scan(&denied); err != nil {
			return err
		}
		if denied != 0 {
			return delegateDenied("policy_denied")
		}
	}
	return nil
}

// CheckDelegateAuthority checks only the pinned identities in a consistent Store
// snapshot. Permission loss is a normal Run conflict, not a Manager failure.
func (s *Store) CheckDelegateAuthority(sessionID, projectID, descriptor string, at time.Time) error {
	a, err := ParseDelegateAuthority(descriptor)
	if err != nil {
		return err
	}
	return s.Update(func(t *Tx) error { return checkDelegateAuthority(t.tx, sessionID, projectID, a, at) })
}

type DelegateRevokeResult struct {
	GrantID         string   `json:"grant_id"`
	Revoked         bool     `json:"revoked"`
	AffectedRunIDs  []string `json:"affected_run_ids"`
	CleanupComplete bool     `json:"cleanup_complete"`
}

// delegateAffectedRuns reads persisted queued and running role Runs, including
// those without an in-memory lease. The descriptor is bounded before decoding.
func delegateAffectedRuns(q querier, grantID string, limit int) ([]string, int, error) {
	rows, err := q.Query(`SELECT CASE WHEN ?>0 THEN substr(id,1,257) ELSE id END,authority_descriptor FROM runs WHERE role='browser_executor' AND status IN ('queued','running') AND length(CAST(authority_descriptor AS BLOB))<=? ORDER BY id`, limit, MaxStoredDelegateAuthorityBytes)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	ids, count := []string{}, 0
	for rows.Next() {
		var id, descriptor string
		if err := rows.Scan(&id, &descriptor); err != nil {
			return nil, 0, err
		}
		a, err := ParseDelegateAuthority(descriptor)
		if err != nil {
			continue
		}
		for _, g := range a.Grants {
			if g.Verb == VerbBrowserBrowse && g.ID == grantID {
				count++
				if limit <= 0 || len(ids) < limit {
					ids = append(ids, id)
				}
				break
			}
		}
	}
	return ids, count, rows.Err()
}

// RequestDelegateCancel is the signed-operator path. Caller authentication stays
// at IPC; Core restricts the target and atomically journals the local UI actor.
func (s *Store) RequestDelegateCancel(runID string, at time.Time) (Run, error) {
	var out Run
	at = at.UTC().Truncate(time.Millisecond)
	if !delegateTime(at, false) {
		return out, delegateDenied("invalid_time")
	}
	err := s.Update(func(t *Tx) error {
		r, err := t.GetRun(runID)
		if err != nil {
			return err
		}
		if r.Role != "browser_executor" {
			return delegateDenied("role_mismatch")
		}
		if err := requestRunCancel(t, r, at, `{"actor":"local_ui"}`); err != nil {
			return err
		}
		out = *r
		return nil
	})
	return out, err
}

// RevokeDelegateGrant revokes only the exact pinned non-Once browse grant. Grant
// state, revocation audit and every persisted cancel request commit together.
// The caller drains leases/Manager outside this transaction before claiming cleanup.
func (s *Store) RevokeDelegateGrant(runID, grantID string, at time.Time) (DelegateRevokeResult, error) {
	out := DelegateRevokeResult{GrantID: grantID, AffectedRunIDs: []string{}}
	at = at.UTC().Truncate(time.Millisecond)
	if !delegateTime(at, false) {
		return out, delegateDenied("invalid_time")
	}
	err := s.Update(func(t *Tx) error {
		r, err := t.GetRun(runID)
		if err != nil {
			return err
		}
		if r.Role != "browser_executor" {
			return delegateDenied("role_mismatch")
		}
		a, err := ParseDelegateAuthority(r.AuthorityDescriptor)
		if err != nil {
			return err
		}
		var pin *DelegateGrant
		for i := range a.Grants {
			if a.Grants[i].ID == grantID && a.Grants[i].Verb == VerbBrowserBrowse {
				pin = &a.Grants[i]
				break
			}
		}
		if pin == nil {
			return delegateDenied("grant_binding_mismatch")
		}
		g, err := t.GetGrant(grantID)
		if err != nil {
			return err
		}
		if !delegateGrantMatches(*g, *pin) || (g.Scope == ScopeSession && g.SessionID != r.SessionID) || (g.Scope == ScopeProject && g.ProjectID != r.ProjectID) {
			return delegateDenied("grant_binding_mismatch")
		}
		return revokeBrowseGrant(t, *g, StreamRun(r.ID), r.SessionID, r.ProjectID, "local_ui", "delegate_revoke", at, &out)
	})
	if err != nil {
		return DelegateRevokeResult{}, err
	}
	return out, nil
}

// Both management surfaces share this transaction: no cancellation or revoke
// event can commit without the exact grant tombstone, including queued Runs.
func revokeBrowseGrant(t *Tx, g Grant, stream, sessionID, projectID, actor, reason string, at time.Time, out *DelegateRevokeResult) error {
	ids, _, err := delegateAffectedRuns(t.tx, g.ID, 0)
	if err != nil {
		return err
	}
	if g.RevokedAt.IsZero() {
		if _, err := t.tx.Exec(`UPDATE grants SET revoked_at=? WHERE id=? AND revoked_at=0`, ms(at), g.ID); err != nil {
			return err
		}
		payload, _ := json.Marshal(struct {
			GrantID string `json:"grant_id"`
			Actor   string `json:"actor"`
			Reason  string `json:"reason"`
		}{g.ID, actor, reason})
		if _, err := t.AppendEvent(Event{Stream: stream, At: at, SessionID: sessionID, ProjectID: projectID, Source: SourcePolicy, Kind: "policy.grant.revoked", Payload: string(payload)}); err != nil {
			return err
		}
	}
	cancelPayload, _ := json.Marshal(struct {
		Actor  string `json:"actor"`
		Reason string `json:"reason"`
	}{actor, reason})
	for _, id := range ids {
		affected, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if err := requestRunCancel(t, affected, at, string(cancelPayload)); err != nil {
			return err
		}
	}
	out.Revoked, out.AffectedRunIDs = true, ids
	return nil
}

func checkDelegateRunAdmission(t *Tx, r Run, at time.Time) error {
	a, err := ParseDelegateAuthority(r.AuthorityDescriptor)
	if err != nil {
		return err
	}
	if r.Provider != a.Provider || r.Model != a.Model || r.Thinking != a.Thinking || r.Autonomy != "browser-only" || r.Root != "" || r.ContinuesRunID != "" || !r.Deadline.Equal(a.Deadline) || len(r.Task) == 0 || len(r.Task) > a.MaxTaskBytes || r.TimeoutSeconds < 1 || r.TimeoutSeconds > a.MaxWallSeconds || a.Deadline.After(a.AdmittedAt.Add(time.Duration(r.TimeoutSeconds)*time.Second)) {
		return fmt.Errorf("%w: delegate snapshot mismatch", ErrRunConflict)
	}
	return checkDelegateAuthority(t.tx, r.SessionID, r.ProjectID, a, at)
}
