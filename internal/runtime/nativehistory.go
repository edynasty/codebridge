package runtime

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
)

// NativeHistoryBinding is local-only authority resolved from a single read snapshot.
// NativeID and Locator must never be serialized to a client.
type NativeHistoryBinding struct {
	StoreID           string
	RunID             string
	SessionID         string
	ProjectID         string
	ProviderSessionID string
	Provider          string
	NativeID          string
	Locator           string
	CanHistory        bool
	CanResume         bool
	CreatedAt         int64
	UpdatedAt         int64
}

var ErrNativeHistoryBinding = errors.New("runtime: unsafe native history binding")

// ResolveNativeHistoryBinding checks every Run sharing the native binding, not
// just the requested Run. It never creates, repairs or migrates durable state.
func (s *Store) ResolveNativeHistoryBinding(ctx context.Context, id string) (NativeHistoryBinding, error) {
	var b NativeHistoryBinding
	if len(id) > 256 || checkID(id, idRun) != nil {
		return b, ErrNativeHistoryBinding
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.session_id,COALESCE(r.project_id,''),COALESCE(r.provider_session_id,''),r.provider FROM runs r WHERE r.id=?`, id).Scan(&b.RunID, &b.SessionID, &b.ProjectID, &b.ProviderSessionID, &b.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, err
	}
	if checkID(b.SessionID, idSession) != nil || checkID(b.ProjectID, idProject) != nil || len(b.SessionID) > 256 || len(b.ProjectID) > 256 || len(b.Provider) > 256 {
		return b, ErrNativeHistoryBinding
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions s JOIN projects p ON p.id=s.project_id WHERE s.id=? AND s.project_id=?`, b.SessionID, b.ProjectID).Scan(&count)
	if err != nil {
		return b, err
	}
	if count != 1 {
		return b, ErrNativeHistoryBinding
	}
	if b.ProviderSessionID == "" {
		return b, tx.Commit()
	}
	var provider, project string
	var history, resume int
	err = tx.QueryRowContext(ctx, `SELECT provider,COALESCE(project_id,''),native_id,locator,can_history,can_resume,created_at,updated_at FROM provider_sessions WHERE id=?`, b.ProviderSessionID).Scan(&provider, &project, &b.NativeID, &b.Locator, &history, &resume, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return b, ErrNativeHistoryBinding
	}
	if (history != 0 && history != 1) || (resume != 0 && resume != 1) {
		return b, ErrNativeHistoryBinding
	}
	b.CanHistory = history == 1
	b.CanResume = resume == 1
	if provider != b.Provider || project != b.ProjectID || b.NativeID == "" || len(b.NativeID) > 1024 || len(b.Locator) > 4096 || len(b.Provider) > 256 || checkID(b.SessionID, idSession) != nil || checkID(b.ProjectID, idProject) != nil || checkID(b.ProviderSessionID, idProviderSession) != nil {
		return b, ErrNativeHistoryBinding
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE provider_session_id=? AND (session_id<>? OR COALESCE(project_id,'')<>? OR provider<>?)`, b.ProviderSessionID, b.SessionID, b.ProjectID, b.Provider).Scan(&count)
	if err != nil {
		return b, err
	}
	if count != 0 {
		return b, ErrNativeHistoryBinding
	}
	err = tx.QueryRowContext(ctx, `SELECT value FROM store_meta WHERE key='install_id'`).Scan(&b.StoreID)
	if err != nil || len(b.StoreID) != 32 {
		return b, ErrNativeHistoryBinding
	}
	if value, e := hex.DecodeString(b.StoreID); e != nil || len(value) != 16 {
		return b, ErrNativeHistoryBinding
	}
	return b, tx.Commit()
}
