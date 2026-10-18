package runtime

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NativeShellGrant is explicit owner-created authority to execute arbitrary
// non-interactive shell commands as the daemon's macOS user. It is deliberately
// not path-scoped: shell programs can traverse beyond cwd and inherit every OS
// permission held by that user/process.
type NativeShellGrant struct {
	ID             string
	CallerClass    CallerClass
	PrincipalID    string
	PrincipalLabel string
	CreatedAt      time.Time
	RevokedAt      time.Time
	RevokeReason   string
}

func newNativeShellGrantID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: native shell grant id: %w", err)
	}
	return "nsg_" + hex.EncodeToString(buf[:]), nil
}

func validateNativeShellGrant(g NativeShellGrant) (NativeShellGrant, error) {
	if g.CallerClass != CallerRemoteAI && g.CallerClass != CallerLocalMCP {
		return NativeShellGrant{}, errors.New("runtime: invalid native shell caller class")
	}
	g.PrincipalID = strings.TrimSpace(g.PrincipalID)
	g.PrincipalLabel = strings.TrimSpace(g.PrincipalLabel)
	if g.PrincipalID == "" || len(g.PrincipalID) > 512 || len(g.PrincipalLabel) > 512 {
		return NativeShellGrant{}, errors.New("runtime: invalid native shell grant bounds")
	}
	return g, nil
}

// CreateNativeShellGrant commits authority and its journal event atomically.
func (s *Store) CreateNativeShellGrant(g NativeShellGrant) (NativeShellGrant, error) {
	var err error
	g, err = validateNativeShellGrant(g)
	if err != nil {
		return NativeShellGrant{}, err
	}
	g.ID, err = newNativeShellGrantID()
	if err != nil {
		return NativeShellGrant{}, err
	}
	g.CreatedAt = s.now().UTC()
	err = s.Update(func(tx *Tx) error {
		if _, err := tx.tx.Exec(`INSERT INTO native_shell_grants
			(id,caller_class,principal_id,principal_label,created_ms) VALUES(?,?,?,?,?)`,
			g.ID, g.CallerClass, g.PrincipalID, g.PrincipalLabel, ms(g.CreatedAt)); err != nil {
			return fmt.Errorf("runtime: create native shell grant: %w", err)
		}
		payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "scope": "macos_user_identity"})
		_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_shell.grant.created", At: g.CreatedAt, Payload: string(payload)})
		return err
	})
	return g, err
}

const nativeShellGrantColumns = `id,caller_class,principal_id,principal_label,created_ms,revoked_ms,revoke_reason`

func scanNativeShellGrant(row rowScanner) (NativeShellGrant, error) {
	var g NativeShellGrant
	var createdMS, revokedMS int64
	if err := row.Scan(&g.ID, &g.CallerClass, &g.PrincipalID, &g.PrincipalLabel, &createdMS, &revokedMS, &g.RevokeReason); err != nil {
		return NativeShellGrant{}, err
	}
	g.CreatedAt, g.RevokedAt = timeFromMS(createdMS), timeFromMS(revokedMS)
	return g, nil
}

func (s *Store) LiveNativeShellGrant(class CallerClass, principalID string) (*NativeShellGrant, error) {
	g, err := scanNativeShellGrant(s.db.QueryRow(`SELECT `+nativeShellGrantColumns+` FROM native_shell_grants WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: read native shell grant: %w", err)
	}
	return &g, nil
}

func (s *Store) ListNativeShellGrants() ([]NativeShellGrant, error) {
	rows, err := s.db.Query(`SELECT ` + nativeShellGrantColumns + ` FROM native_shell_grants ORDER BY created_ms DESC,id DESC LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list native shell grants: %w", err)
	}
	defer rows.Close()
	var out []NativeShellGrant
	for rows.Next() {
		g, err := scanNativeShellGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RevokeNativeShellGrant(id, reason string) (NativeShellGrant, error) {
	reason = strings.TrimSpace(reason)
	if id == "" || len(id) > 256 || reason == "" || len(reason) > 128 {
		return NativeShellGrant{}, errors.New("runtime: invalid native shell revocation")
	}
	var out NativeShellGrant
	err := s.Update(func(tx *Tx) error {
		g, err := scanNativeShellGrant(tx.tx.QueryRow(`SELECT `+nativeShellGrantColumns+` FROM native_shell_grants WHERE id=?`, id))
		if err != nil {
			return err
		}
		if !g.RevokedAt.IsZero() {
			out = g
			return nil
		}
		now := s.now().UTC()
		if _, err := tx.tx.Exec(`UPDATE native_shell_grants SET revoked_ms=?,revoke_reason=? WHERE id=? AND revoked_ms=0`, ms(now), reason, id); err != nil {
			return err
		}
		g.RevokedAt, g.RevokeReason = now, reason
		out = g
		payload, _ := json.Marshal(map[string]any{"grant_id": id, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "reason": reason})
		_, err = tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_shell.grant.revoked", At: now, Payload: string(payload)})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return NativeShellGrant{}, ErrNotFound
	}
	return out, err
}
