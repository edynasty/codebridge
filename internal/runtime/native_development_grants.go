package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// NativeDevelopmentGrants is the atomic owner decision behind the default
// "Full Development Access" UX. Files and shell remain distinct grants for
// enforcement, audit, and advanced management.
type NativeDevelopmentGrants struct {
	Files NativeFileGrant
	Shell NativeShellGrant
}

func validateNativeDevelopmentPair(files NativeFileGrant, shell NativeShellGrant) (NativeFileGrant, NativeShellGrant, error) {
	var err error
	files, err = validateNativeFileGrant(files)
	if err != nil {
		return NativeFileGrant{}, NativeShellGrant{}, err
	}
	shell, err = validateNativeShellGrant(shell)
	if err != nil {
		return NativeFileGrant{}, NativeShellGrant{}, err
	}
	if files.CallerClass != shell.CallerClass || files.PrincipalID != shell.PrincipalID || files.PrincipalLabel != shell.PrincipalLabel {
		return NativeFileGrant{}, NativeShellGrant{}, errors.New("runtime: native development principal mismatch")
	}
	if !files.Broad || len(files.Roots) != 1 || files.Roots[0] != string(filepath.Separator) ||
		strings.Join(files.Actions, ",") != "edit,list,read,write" {
		return NativeFileGrant{}, NativeShellGrant{}, errors.New("runtime: full development files scope required")
	}
	return files, shell, nil
}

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

func insertNativeDevelopmentPairTx(tx *Tx, files NativeFileGrant, shell NativeShellGrant) error {
	roots, _ := json.Marshal(files.Roots)
	actions, _ := json.Marshal(files.Actions)
	if _, err := tx.tx.Exec(`INSERT INTO native_file_grants
		(id,caller_class,principal_id,principal_label,roots_json,actions_json,broad,created_ms)
		VALUES(?,?,?,?,?,?,?,?)`, files.ID, files.CallerClass, files.PrincipalID, files.PrincipalLabel, string(roots), string(actions), files.Broad, ms(files.CreatedAt)); err != nil {
		return fmt.Errorf("runtime: create full development file grant: %w", err)
	}
	filePayload, _ := json.Marshal(map[string]any{"grant_id": files.ID, "caller_class": files.CallerClass, "principal_id": files.PrincipalID, "roots": files.Roots, "actions": files.Actions, "broad": files.Broad, "combined": true})
	if _, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_file.grant.created", At: files.CreatedAt, Payload: string(filePayload)}); err != nil {
		return err
	}
	if _, err := tx.tx.Exec(`INSERT INTO native_shell_grants
		(id,caller_class,principal_id,principal_label,created_ms) VALUES(?,?,?,?,?)`,
		shell.ID, shell.CallerClass, shell.PrincipalID, shell.PrincipalLabel, ms(shell.CreatedAt)); err != nil {
		return fmt.Errorf("runtime: create full development shell grant: %w", err)
	}
	shellPayload, _ := json.Marshal(map[string]any{"grant_id": shell.ID, "caller_class": shell.CallerClass, "principal_id": shell.PrincipalID, "scope": "macos_user_identity", "combined": true})
	_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_shell.grant.created", At: shell.CreatedAt, Payload: string(shellPayload)})
	return err
}

// ReplaceNativeDevelopmentGrants atomically upgrades disabled or partial
// authority to the exact broad Files + Shell pair. A failed insert rolls back
// both new grants and any replacement revocations.
func (s *Store) ReplaceNativeDevelopmentGrants(files NativeFileGrant, shell NativeShellGrant) (NativeDevelopmentGrants, error) {
	files, shell, err := validateNativeDevelopmentPair(files, shell)
	if err != nil {
		return NativeDevelopmentGrants{}, err
	}
	files.ID, err = newNativeFileGrantID()
	if err != nil {
		return NativeDevelopmentGrants{}, err
	}
	shell.ID, err = newNativeShellGrantID()
	if err != nil {
		return NativeDevelopmentGrants{}, err
	}
	files.CreatedAt = s.now().UTC()
	shell.CreatedAt = files.CreatedAt
	err = s.Update(func(tx *Tx) error {
		oldFiles, err := liveNativeFileGrantTx(tx.tx, files.CallerClass, files.PrincipalID)
		if err != nil {
			return err
		}
		oldShell, err := liveNativeShellGrantTx(tx.tx, shell.CallerClass, shell.PrincipalID)
		if err != nil {
			return err
		}
		if err := revokeNativeFileGrantTx(tx, oldFiles, "replaced_by_full_development_access", files.CreatedAt); err != nil {
			return err
		}
		if err := revokeNativeShellGrantTx(tx, oldShell, "replaced_by_full_development_access", files.CreatedAt); err != nil {
			return err
		}
		return insertNativeDevelopmentPairTx(tx, files, shell)
	})
	if err != nil {
		return NativeDevelopmentGrants{}, err
	}
	return NativeDevelopmentGrants{Files: files, Shell: shell}, nil
}

// RevokeNativeDevelopmentGrants atomically revokes every live part of the
// combined capability for one authenticated principal. It also repairs a
// pre-existing partial state by revoking the remaining half.
func (s *Store) RevokeNativeDevelopmentGrants(class CallerClass, principalID, reason string) (NativeDevelopmentGrants, error) {
	principalID, reason = strings.TrimSpace(principalID), strings.TrimSpace(reason)
	if (class != CallerRemoteAI && class != CallerLocalMCP) || principalID == "" || len(principalID) > 512 || reason == "" || len(reason) > 128 {
		return NativeDevelopmentGrants{}, errors.New("runtime: invalid native development revocation")
	}
	var out NativeDevelopmentGrants
	at := s.now().UTC()
	err := s.Update(func(tx *Tx) error {
		files, err := liveNativeFileGrantTx(tx.tx, class, principalID)
		if err != nil {
			return err
		}
		shell, err := liveNativeShellGrantTx(tx.tx, class, principalID)
		if err != nil {
			return err
		}
		if files == nil && shell == nil {
			return ErrNotFound
		}
		if err := revokeNativeFileGrantTx(tx, files, reason, at); err != nil {
			return err
		}
		if err := revokeNativeShellGrantTx(tx, shell, reason, at); err != nil {
			return err
		}
		if files != nil {
			out.Files = *files
		}
		if shell != nil {
			out.Shell = *shell
		}
		return nil
	})
	return out, err
}
