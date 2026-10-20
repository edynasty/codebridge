package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Transactional helpers shared by every authority replacement path. They keep
// revocation of the previous live grant and insertion of the next one in the
// same SQLite transaction so a failed replacement never leaves partial scope.

func liveNativeFileGrantTx(tx *sql.Tx, class CallerClass, principalID string) (*NativeFileGrant, error) {
	g, err := scanNativeFileGrant(tx.QueryRow(`SELECT `+nativeFileGrantColumns+` FROM native_file_grants WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func liveNativeShellGrantTx(tx *sql.Tx, class CallerClass, principalID string) (*NativeShellGrant, error) {
	g, err := scanNativeShellGrant(tx.QueryRow(`SELECT `+nativeShellGrantColumns+` FROM native_shell_grants WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func revokeNativeFileGrantTx(tx *Tx, g *NativeFileGrant, reason string, at time.Time) error {
	if g == nil {
		return nil
	}
	if _, err := tx.tx.Exec(`UPDATE native_file_grants SET revoked_ms=?,revoke_reason=? WHERE id=? AND revoked_ms=0`, ms(at), reason, g.ID); err != nil {
		return err
	}
	g.RevokedAt, g.RevokeReason = at, reason
	payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "reason": reason})
	_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_file.grant.revoked", At: at, Payload: string(payload)})
	return err
}

func revokeNativeShellGrantTx(tx *Tx, g *NativeShellGrant, reason string, at time.Time) error {
	if g == nil {
		return nil
	}
	if _, err := tx.tx.Exec(`UPDATE native_shell_grants SET revoked_ms=?,revoke_reason=? WHERE id=? AND revoked_ms=0`, ms(at), reason, g.ID); err != nil {
		return err
	}
	g.RevokedAt, g.RevokeReason = at, reason
	payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "reason": reason})
	_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_shell.grant.revoked", At: at, Payload: string(payload)})
	return err
}
