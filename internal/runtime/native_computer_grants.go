package runtime

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// NativeComputerGrant is owner-created, principal-bound CodeBridge policy for
// observing and optionally controlling the signed App's real desktop. It does
// not represent or modify macOS TCC consent.
type NativeComputerGrant struct {
	ID             string
	CallerClass    CallerClass
	PrincipalID    string
	PrincipalLabel string
	CanObserve     bool
	CanInput       bool
	Displays       []string
	AppSelectors   []string
	CreatedAt      time.Time
	RevokedAt      time.Time
	RevokeReason   string
}

func newNativeComputerGrantID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: native computer grant id: %w", err)
	}
	return "ncg_" + hex.EncodeToString(buf[:]), nil
}

func canonicalComputerScope(values []string, max int) ([]string, error) {
	if len(values) == 0 || len(values) > max {
		return nil, errors.New("runtime: invalid native computer scope")
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 256 {
			return nil, errors.New("runtime: invalid native computer scope")
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out, nil
}

func validateNativeComputerGrant(g NativeComputerGrant) (NativeComputerGrant, error) {
	if g.CallerClass != CallerRemoteAI && g.CallerClass != CallerLocalMCP {
		return NativeComputerGrant{}, errors.New("runtime: invalid native computer caller class")
	}
	g.PrincipalID = strings.TrimSpace(g.PrincipalID)
	g.PrincipalLabel = strings.TrimSpace(g.PrincipalLabel)
	if g.PrincipalID == "" || len(g.PrincipalID) > 512 || len(g.PrincipalLabel) > 512 || !g.CanObserve {
		return NativeComputerGrant{}, errors.New("runtime: invalid native computer grant bounds")
	}
	var err error
	if g.Displays, err = canonicalComputerScope(g.Displays, 32); err != nil {
		return NativeComputerGrant{}, err
	}
	if g.AppSelectors, err = canonicalComputerScope(g.AppSelectors, 64); err != nil {
		return NativeComputerGrant{}, err
	}
	return g, nil
}

func (s *Store) CreateNativeComputerGrant(g NativeComputerGrant) (NativeComputerGrant, error) {
	var err error
	if g, err = validateNativeComputerGrant(g); err != nil {
		return NativeComputerGrant{}, err
	}
	if g.ID, err = newNativeComputerGrantID(); err != nil {
		return NativeComputerGrant{}, err
	}
	g.CreatedAt = s.now().UTC()
	displays, _ := json.Marshal(g.Displays)
	selectors, _ := json.Marshal(g.AppSelectors)
	err = s.Update(func(tx *Tx) error {
		if _, err := tx.tx.Exec(`INSERT INTO native_computer_grants
			(id,caller_class,principal_id,principal_label,can_observe,can_input,displays_json,app_selectors_json,created_ms)
			VALUES(?,?,?,?,?,?,?,?,?)`, g.ID, g.CallerClass, g.PrincipalID, g.PrincipalLabel, g.CanObserve, g.CanInput, string(displays), string(selectors), ms(g.CreatedAt)); err != nil {
			return fmt.Errorf("runtime: create native computer grant: %w", err)
		}
		payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "can_input": g.CanInput, "displays": g.Displays, "app_selectors": g.AppSelectors})
		_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_computer.grant.created", At: g.CreatedAt, Payload: string(payload)})
		return err
	})
	return g, err
}

const nativeComputerGrantColumns = `id,caller_class,principal_id,principal_label,can_observe,can_input,displays_json,app_selectors_json,created_ms,revoked_ms,revoke_reason`

func scanNativeComputerGrant(row rowScanner) (NativeComputerGrant, error) {
	var g NativeComputerGrant
	var observe, input int
	var displaysJSON, selectorsJSON string
	var createdMS, revokedMS int64
	if err := row.Scan(&g.ID, &g.CallerClass, &g.PrincipalID, &g.PrincipalLabel, &observe, &input, &displaysJSON, &selectorsJSON, &createdMS, &revokedMS, &g.RevokeReason); err != nil {
		return NativeComputerGrant{}, err
	}
	if observe != 1 || (input != 0 && input != 1) || json.Unmarshal([]byte(displaysJSON), &g.Displays) != nil || json.Unmarshal([]byte(selectorsJSON), &g.AppSelectors) != nil {
		return NativeComputerGrant{}, errors.New("runtime: corrupt native computer grant")
	}
	g.CanObserve, g.CanInput = true, input == 1
	g.CreatedAt, g.RevokedAt = timeFromMS(createdMS), timeFromMS(revokedMS)
	return g, nil
}

func (s *Store) LiveNativeComputerGrant(class CallerClass, principalID string) (*NativeComputerGrant, error) {
	g, err := scanNativeComputerGrant(s.db.QueryRow(`SELECT `+nativeComputerGrantColumns+` FROM native_computer_grants WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: read native computer grant: %w", err)
	}
	return &g, nil
}

func (s *Store) ListNativeComputerGrants() ([]NativeComputerGrant, error) {
	rows, err := s.db.Query(`SELECT ` + nativeComputerGrantColumns + ` FROM native_computer_grants ORDER BY created_ms DESC,id DESC LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list native computer grants: %w", err)
	}
	defer rows.Close()
	var out []NativeComputerGrant
	for rows.Next() {
		g, err := scanNativeComputerGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RevokeNativeComputerGrant(id, reason string) (NativeComputerGrant, error) {
	reason = strings.TrimSpace(reason)
	if id == "" || len(id) > 256 || reason == "" || len(reason) > 128 {
		return NativeComputerGrant{}, errors.New("runtime: invalid native computer revocation")
	}
	var out NativeComputerGrant
	err := s.Update(func(tx *Tx) error {
		g, err := scanNativeComputerGrant(tx.tx.QueryRow(`SELECT `+nativeComputerGrantColumns+` FROM native_computer_grants WHERE id=?`, id))
		if err != nil {
			return err
		}
		if !g.RevokedAt.IsZero() {
			out = g
			return nil
		}
		now := s.now().UTC()
		if _, err := tx.tx.Exec(`UPDATE native_computer_grants SET revoked_ms=?,revoke_reason=? WHERE id=? AND revoked_ms=0`, ms(now), reason, id); err != nil {
			return err
		}
		g.RevokedAt, g.RevokeReason = now, reason
		out = g
		payload, _ := json.Marshal(map[string]any{"grant_id": id, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "reason": reason})
		_, err = tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_computer.grant.revoked", At: now, Payload: string(payload)})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return NativeComputerGrant{}, ErrNotFound
	}
	return out, err
}

// ActiveComputerSessionIDs returns nonterminal Computer sessions owned by a
// caller class. Revocation uses it to release volatile App state and close the
// durable projections without affecting another authenticated caller.
func (s *Store) ActiveComputerSessionIDs(class CallerClass) ([]string, error) {
	rows, err := s.db.Query(`SELECT c.id FROM computer_sessions c JOIN sessions s ON s.id=c.session_id
		WHERE s.caller_class=? AND c.state NOT IN ('closed','failed') ORDER BY c.created_at,c.id`, class)
	if err != nil {
		return nil, fmt.Errorf("runtime: list active computer sessions: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
