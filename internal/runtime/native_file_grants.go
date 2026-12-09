package runtime

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// NativeFileGrant is owner-created durable CodeBridge policy. It does not
// represent or modify macOS TCC consent.
type NativeFileGrant struct {
	ID             string
	CallerClass    CallerClass
	PrincipalID    string
	PrincipalLabel string
	Roots          []string
	Actions        []string
	Broad          bool
	CreatedAt      time.Time
	RevokedAt      time.Time
	RevokeReason   string
}

func newNativeFileGrantID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: native file grant id: %w", err)
	}
	return "nfg_" + hex.EncodeToString(buf[:]), nil
}

func validateNativeFileGrant(g NativeFileGrant) (NativeFileGrant, error) {
	if g.CallerClass != CallerRemoteAI && g.CallerClass != CallerLocalMCP {
		return NativeFileGrant{}, errors.New("runtime: invalid native file caller class")
	}
	g.PrincipalID = strings.TrimSpace(g.PrincipalID)
	g.PrincipalLabel = strings.TrimSpace(g.PrincipalLabel)
	if g.PrincipalID == "" || len(g.PrincipalID) > 512 || len(g.PrincipalLabel) > 512 || len(g.Roots) == 0 || len(g.Roots) > 64 || len(g.Actions) == 0 || len(g.Actions) > 4 {
		return NativeFileGrant{}, errors.New("runtime: invalid native file grant bounds")
	}
	roots := make([]string, 0, len(g.Roots))
	seenRoots := map[string]bool{}
	for _, root := range g.Roots {
		if !filepath.IsAbs(root) || len(root) > 4096 {
			return NativeFileGrant{}, errors.New("runtime: native file roots must be bounded absolute paths")
		}
		root = filepath.Clean(root)
		if !seenRoots[root] {
			seenRoots[root] = true
			roots = append(roots, root)
		}
	}
	sort.Strings(roots)
	actions := make([]string, 0, len(g.Actions))
	seenActions := map[string]bool{}
	for _, action := range g.Actions {
		switch action {
		case "read", "list", "write", "edit":
		default:
			return NativeFileGrant{}, errors.New("runtime: invalid native file action")
		}
		if !seenActions[action] {
			seenActions[action] = true
			actions = append(actions, action)
		}
	}
	sort.Strings(actions)
	g.Roots, g.Actions = roots, actions
	g.Broad = len(roots) == 1 && roots[0] == string(filepath.Separator)
	return g, nil
}

// CreateNativeFileGrant commits policy and audit together. A principal has at
// most one live grant; changing scope requires revocation followed by a new
// visible owner gesture.
func (s *Store) CreateNativeFileGrant(g NativeFileGrant) (NativeFileGrant, error) {
	var err error
	g, err = validateNativeFileGrant(g)
	if err != nil {
		return NativeFileGrant{}, err
	}
	g.ID, err = newNativeFileGrantID()
	if err != nil {
		return NativeFileGrant{}, err
	}
	g.CreatedAt = s.now().UTC()
	roots, _ := json.Marshal(g.Roots)
	actions, _ := json.Marshal(g.Actions)
	err = s.Update(func(tx *Tx) error {
		if _, err := tx.tx.Exec(`INSERT INTO native_file_grants
			(id,caller_class,principal_id,principal_label,roots_json,actions_json,broad,created_ms)
			VALUES(?,?,?,?,?,?,?,?)`, g.ID, g.CallerClass, g.PrincipalID, g.PrincipalLabel, string(roots), string(actions), g.Broad, ms(g.CreatedAt)); err != nil {
			return fmt.Errorf("runtime: create native file grant: %w", err)
		}
		payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "roots": g.Roots, "actions": g.Actions, "broad": g.Broad})
		_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_file.grant.created", At: g.CreatedAt, Payload: string(payload)})
		return err
	})
	return g, err
}

func scanNativeFileGrant(row rowScanner) (NativeFileGrant, error) {
	var g NativeFileGrant
	var rootsJSON, actionsJSON string
	var createdMS, revokedMS int64
	if err := row.Scan(&g.ID, &g.CallerClass, &g.PrincipalID, &g.PrincipalLabel, &rootsJSON, &actionsJSON, &g.Broad, &createdMS, &revokedMS, &g.RevokeReason); err != nil {
		return NativeFileGrant{}, err
	}
	if json.Unmarshal([]byte(rootsJSON), &g.Roots) != nil || json.Unmarshal([]byte(actionsJSON), &g.Actions) != nil {
		return NativeFileGrant{}, errors.New("runtime: corrupt native file grant")
	}
	g.CreatedAt, g.RevokedAt = timeFromMS(createdMS), timeFromMS(revokedMS)
	return g, nil
}

const nativeFileGrantColumns = `id,caller_class,principal_id,principal_label,roots_json,actions_json,broad,created_ms,revoked_ms,revoke_reason`

func (s *Store) LiveNativeFileGrant(class CallerClass, principalID string) (*NativeFileGrant, error) {
	g, err := scanNativeFileGrant(s.db.QueryRow(`SELECT `+nativeFileGrantColumns+` FROM native_file_grants WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: read native file grant: %w", err)
	}
	if expired, err := s.trustedGrantExpired(class, principalID, g.CreatedAt); err != nil || expired {
		return nil, err
	}
	return &g, nil
}

func (s *Store) ListNativeFileGrants() ([]NativeFileGrant, error) {
	rows, err := s.db.Query(`SELECT ` + nativeFileGrantColumns + ` FROM native_file_grants ORDER BY created_ms DESC,id DESC LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list native file grants: %w", err)
	}
	defer rows.Close()
	var out []NativeFileGrant
	for rows.Next() {
		g, err := scanNativeFileGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RevokeNativeFileGrant(id, reason string) (NativeFileGrant, error) {
	reason = strings.TrimSpace(reason)
	if id == "" || len(id) > 256 || reason == "" || len(reason) > 128 {
		return NativeFileGrant{}, errors.New("runtime: invalid native file revocation")
	}
	var out NativeFileGrant
	err := s.Update(func(tx *Tx) error {
		g, err := scanNativeFileGrant(tx.tx.QueryRow(`SELECT `+nativeFileGrantColumns+` FROM native_file_grants WHERE id=?`, id))
		if err != nil {
			return err
		}
		if !g.RevokedAt.IsZero() {
			out = g
			return nil
		}
		now := s.now().UTC()
		if _, err := tx.tx.Exec(`UPDATE native_file_grants SET revoked_ms=?,revoke_reason=? WHERE id=? AND revoked_ms=0`, ms(now), reason, id); err != nil {
			return err
		}
		g.RevokedAt, g.RevokeReason = now, reason
		out = g
		payload, _ := json.Marshal(map[string]any{"grant_id": id, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "reason": reason})
		_, err = tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_file.grant.revoked", At: now, Payload: string(payload)})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return NativeFileGrant{}, ErrNotFound
	}
	return out, err
}
