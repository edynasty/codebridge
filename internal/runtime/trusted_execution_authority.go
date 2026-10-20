package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// TrustedExecutionAuthority is the atomic product decision behind unattended
// execution. Policy is the admission ceiling; Files and Shell are the existing
// enforcement grants consumed by the native MCP tools. Computer trust remains
// separate because macOS TCC and the App arbiter are independent prerequisites.
type TrustedExecutionAuthority struct {
	Policy TrustedExecutionPolicy
	Files  *NativeFileGrant
	Shell  *NativeShellGrant
}

func validateTrustedExecutionAuthority(p TrustedExecutionPolicy, files *NativeFileGrant, shell *NativeShellGrant) (TrustedExecutionPolicy, *NativeFileGrant, *NativeShellGrant, error) {
	var err error
	p, err = validateTrustedExecutionPolicy(p)
	if err != nil {
		return TrustedExecutionPolicy{}, nil, nil, err
	}
	if p.FileAccess == "none" {
		if files != nil || shell != nil {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: file authority exceeds trusted execution policy")
		}
	} else {
		if files == nil {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution file grant required")
		}
		validated, fileErr := validateNativeFileGrant(*files)
		if fileErr != nil {
			return TrustedExecutionPolicy{}, nil, nil, fileErr
		}
		files = &validated
		want := "list,read"
		if p.FileAccess == "workspace_write" {
			want = "edit,list,read,write"
		}
		if strings.Join(files.Actions, ",") != want || files.Broad {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution file scope mismatch")
		}
	}
	if p.ShellEnabled {
		if shell == nil {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution shell grant required")
		}
		validated, shellErr := validateNativeShellGrant(*shell)
		if shellErr != nil {
			return TrustedExecutionPolicy{}, nil, nil, shellErr
		}
		shell = &validated
		if shell.Scope != "project" || shell.AllowNetwork != p.ShellNetwork || files == nil || strings.Join(shell.Roots, "\x00") != strings.Join(files.Roots, "\x00") {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution shell scope mismatch")
		}
	} else if shell != nil {
		return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: shell authority exceeds trusted execution policy")
	}
	for _, grant := range []*NativeFileGrant{files} {
		if grant != nil && (grant.CallerClass != p.CallerClass || grant.PrincipalID != p.PrincipalID || grant.PrincipalLabel != p.PrincipalLabel) {
			return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution principal mismatch")
		}
	}
	if shell != nil && (shell.CallerClass != p.CallerClass || shell.PrincipalID != p.PrincipalID || shell.PrincipalLabel != p.PrincipalLabel) {
		return TrustedExecutionPolicy{}, nil, nil, errors.New("runtime: trusted execution principal mismatch")
	}
	return p, files, shell, nil
}

func insertTrustedNativeFileTx(tx *Tx, g NativeFileGrant) error {
	roots, _ := json.Marshal(g.Roots)
	actions, _ := json.Marshal(g.Actions)
	if _, err := tx.tx.Exec(`INSERT INTO native_file_grants
		(id,caller_class,principal_id,principal_label,roots_json,actions_json,broad,created_ms)
		VALUES(?,?,?,?,?,?,?,?)`, g.ID, g.CallerClass, g.PrincipalID, g.PrincipalLabel, string(roots), string(actions), g.Broad, ms(g.CreatedAt)); err != nil {
		return fmt.Errorf("runtime: create trusted execution file grant: %w", err)
	}
	payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "roots": g.Roots, "actions": g.Actions, "trusted_execution": true})
	_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_file.grant.created", At: g.CreatedAt, Payload: string(payload)})
	return err
}

func insertTrustedNativeShellTx(tx *Tx, g NativeShellGrant) error {
	roots, _ := json.Marshal(g.Roots)
	if _, err := tx.tx.Exec(`INSERT INTO native_shell_grants
		(id,caller_class,principal_id,principal_label,scope,roots_json,allow_network,created_ms)
		VALUES(?,?,?,?,?,?,?,?)`, g.ID, g.CallerClass, g.PrincipalID, g.PrincipalLabel, g.Scope, string(roots), g.AllowNetwork, ms(g.CreatedAt)); err != nil {
		return fmt.Errorf("runtime: create trusted execution shell grant: %w", err)
	}
	payload, _ := json.Marshal(map[string]any{"grant_id": g.ID, "caller_class": g.CallerClass, "principal_id": g.PrincipalID, "scope": g.Scope, "roots": g.Roots, "allow_network": g.AllowNetwork, "trusted_execution": true})
	_, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourceSystem, Kind: "native_shell.grant.created", At: g.CreatedAt, Payload: string(payload)})
	return err
}

// ReplaceTrustedExecutionAuthority replaces policy, Native Files and bounded
// Shell authority in one SQLite transaction. Process admission is serialized by
// the daemon gates around this operation.
func (s *Store) ReplaceTrustedExecutionAuthority(p TrustedExecutionPolicy, files *NativeFileGrant, shell *NativeShellGrant) (TrustedExecutionAuthority, error) {
	p, files, shell, err := validateTrustedExecutionAuthority(p, files, shell)
	if err != nil {
		return TrustedExecutionAuthority{}, err
	}
	now := s.now().UTC()
	if files != nil {
		files.ID, err = newNativeFileGrantID()
		if err != nil {
			return TrustedExecutionAuthority{}, err
		}
		files.CreatedAt = now
	}
	if shell != nil {
		shell.ID, err = newNativeShellGrantID()
		if err != nil {
			return TrustedExecutionAuthority{}, err
		}
		shell.CreatedAt = now
	}
	var out TrustedExecutionAuthority
	err = s.Update(func(tx *Tx) error {
		oldFiles, err := liveNativeFileGrantTx(tx.tx, p.CallerClass, p.PrincipalID)
		if err != nil {
			return err
		}
		oldShell, err := liveNativeShellGrantTx(tx.tx, p.CallerClass, p.PrincipalID)
		if err != nil {
			return err
		}
		if err := revokeNativeFileGrantTx(tx, oldFiles, "replaced_by_trusted_execution", now); err != nil {
			return err
		}
		if err := revokeNativeShellGrantTx(tx, oldShell, "replaced_by_trusted_execution", now); err != nil {
			return err
		}
		if files != nil {
			if err := insertTrustedNativeFileTx(tx, *files); err != nil {
				return err
			}
		}
		if shell != nil {
			if err := insertTrustedNativeShellTx(tx, *shell); err != nil {
				return err
			}
		}
		stored, err := putTrustedExecutionPolicyTx(tx, p, now)
		if err != nil {
			return err
		}
		out.Policy = stored
		out.Files, out.Shell = files, shell
		return nil
	})
	return out, err
}

// RevokeTrustedExecutionAuthority atomically ends the product policy and its
// Native Files/Shell enforcement grants. It is idempotent when nothing remains.
func (s *Store) RevokeTrustedExecutionAuthority(class CallerClass, principalID, reason string) (TrustedExecutionAuthority, error) {
	principalID, reason = strings.TrimSpace(principalID), strings.TrimSpace(reason)
	if (class != CallerRemoteAI && class != CallerLocalMCP) || principalID == "" || len(principalID) > 512 || reason == "" || len(reason) > 128 {
		return TrustedExecutionAuthority{}, errors.New("runtime: invalid trusted execution revocation")
	}
	var out TrustedExecutionAuthority
	now := s.now().UTC()
	err := s.Update(func(tx *Tx) error {
		p, pErr := scanTrustedExecutionPolicy(tx.tx.QueryRow(`SELECT `+trustedExecutionColumns+` FROM trusted_execution_policies WHERE caller_class=? AND principal_id=? AND revoked_ms=0`, class, principalID))
		if pErr != nil && !errors.Is(pErr, sql.ErrNoRows) {
			return pErr
		}
		files, err := liveNativeFileGrantTx(tx.tx, class, principalID)
		if err != nil {
			return err
		}
		shell, err := liveNativeShellGrantTx(tx.tx, class, principalID)
		if err != nil {
			return err
		}
		if errors.Is(pErr, sql.ErrNoRows) && files == nil && shell == nil {
			return nil
		}
		if !errors.Is(pErr, sql.ErrNoRows) {
			if _, err := tx.tx.Exec(`UPDATE trusted_execution_policies SET revoked_ms=?,revoke_reason=?,updated_ms=? WHERE id=? AND revoked_ms=0`, ms(now), reason, ms(now), p.ID); err != nil {
				return err
			}
			p.RevokedAt, p.RevokeReason, p.UpdatedAt = now, reason, now
			payload, _ := json.Marshal(map[string]any{"policy_id": p.ID, "principal_id": p.PrincipalID, "reason": reason})
			if _, err := tx.AppendEvent(Event{Stream: StreamSystem, Source: SourcePolicy, Kind: "trusted_execution.policy.revoked", At: now, Payload: string(payload)}); err != nil {
				return err
			}
			out.Policy = p
		}
		if err := revokeNativeFileGrantTx(tx, files, reason, now); err != nil {
			return err
		}
		if err := revokeNativeShellGrantTx(tx, shell, reason, now); err != nil {
			return err
		}
		out.Files, out.Shell = files, shell
		return nil
	})
	return out, err
}
