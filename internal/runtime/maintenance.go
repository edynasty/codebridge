package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	// MaxRetainedNativeAuditEvents bounds high-frequency native_file.* and
	// native_shell.* operational audit events on StreamSystem. Grant lifecycle
	// events (*.grant.*), policy events, browser/credential events, and all
	// run:* streams are never pruned.
	MaxRetainedNativeAuditEvents = 2000

	// MaxRetainedHostReportEvents bounds high-frequency computer.state.reported
	// heartbeat events on StreamHost. The latest event and host_state.journal_pos
	// are always preserved.
	MaxRetainedHostReportEvents = 500
)

// WALCheckpointResult mirrors SQLite's PRAGMA wal_checkpoint(TRUNCATE) output.
type WALCheckpointResult struct {
	Busy         int
	LogFrames    int
	Checkpointed int
}

// MaintenanceReport summarizes one bounded store maintenance pass.
type MaintenanceReport struct {
	PrunedSystemEvents int64
	PrunedHostEvents   int64
	WAL                WALCheckpointResult
}

// CheckpointWAL flushes and truncates the SQLite WAL file.
func (s *Store) CheckpointWAL(ctx context.Context) (WALCheckpointResult, error) {
	if s == nil || s.db == nil {
		return WALCheckpointResult{}, errNoStore
	}
	var out WALCheckpointResult
	if err := s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(
		&out.Busy, &out.LogFrames, &out.Checkpointed,
	); err != nil {
		return WALCheckpointResult{}, fmt.Errorf("runtime: wal_checkpoint: %w", err)
	}
	return out, nil
}

// PruneHighVolumeEvents removes old high-frequency operational audit events
// while preserving JournalHead (MAX(pos)), every stream's StreamHead (MAX(seq)),
// host_state.journal_pos, grant/policy/browser/credential events, and all run:* streams.
func (s *Store) PruneHighVolumeEvents(ctx context.Context) (int64, int64, error) {
	return s.pruneHighVolumeEvents(ctx, MaxRetainedNativeAuditEvents, MaxRetainedHostReportEvents)
}

func (s *Store) pruneHighVolumeEvents(ctx context.Context, keepSystem, keepHost int) (int64, int64, error) {
	if s == nil || s.db == nil {
		return 0, 0, errNoStore
	}
	if keepSystem < 1 {
		keepSystem = 1
	}
	if keepHost < 1 {
		keepHost = 1
	}

	var systemPruned, hostPruned int64
	err := s.UpdateContext(ctx, func(tx *Tx) error {
		var maxPos int64
		if err := tx.tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(pos), 0) FROM events`).Scan(&maxPos); err != nil {
			return fmt.Errorf("runtime: prune read max pos: %w", err)
		}
		if maxPos == 0 {
			return nil
		}

		// 1. High-frequency native file/shell operational audit events on StreamSystem.
		var maxSysSeq int64
		if err := tx.tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM events WHERE stream = ?`, StreamSystem).Scan(&maxSysSeq); err != nil {
			return fmt.Errorf("runtime: prune read system head: %w", err)
		}
		var sysCutoff int64
		err := tx.tx.QueryRowContext(ctx, `
			SELECT pos FROM events
			WHERE stream = ?
			  AND kind IN (
				'native_file.request', 'native_file.completed', 'native_file.failed', 'native_file.denied',
				'native_shell.request', 'native_shell.completed', 'native_shell.failed', 'native_shell.denied'
			  )
			ORDER BY pos DESC
			LIMIT 1 OFFSET ?`, StreamSystem, keepSystem).Scan(&sysCutoff)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("runtime: prune find system cutoff: %w", err)
		}
		if err == nil && sysCutoff > 0 {
			res, derr := tx.tx.ExecContext(ctx, `
				DELETE FROM events
				WHERE stream = ?
				  AND pos <= ?
				  AND pos < ?
				  AND seq < ?
				  AND kind IN (
					'native_file.request', 'native_file.completed', 'native_file.failed', 'native_file.denied',
					'native_shell.request', 'native_shell.completed', 'native_shell.failed', 'native_shell.denied'
				  )`, StreamSystem, sysCutoff, maxPos, maxSysSeq)
			if derr != nil {
				return fmt.Errorf("runtime: prune system events: %w", derr)
			}
			if n, rerr := res.RowsAffected(); rerr == nil {
				systemPruned = n
			}
		}

		// 2. High-frequency computer.state.reported heartbeat events on StreamHost.
		var maxHostSeq int64
		if err := tx.tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM events WHERE stream = ?`, StreamHost).Scan(&maxHostSeq); err != nil {
			return fmt.Errorf("runtime: prune read host head: %w", err)
		}
		var hostJournalPos int64
		if err := tx.tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(journal_pos), 0) FROM host_state`).Scan(&hostJournalPos); err != nil {
			return fmt.Errorf("runtime: prune read host journal_pos: %w", err)
		}
		var hostCutoff int64
		err = tx.tx.QueryRowContext(ctx, `
			SELECT pos FROM events
			WHERE stream = ? AND kind = 'computer.state.reported'
			ORDER BY pos DESC
			LIMIT 1 OFFSET ?`, StreamHost, keepHost).Scan(&hostCutoff)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("runtime: prune find host cutoff: %w", err)
		}
		if err == nil && hostCutoff > 0 {
			res, derr := tx.tx.ExecContext(ctx, `
				DELETE FROM events
				WHERE stream = ?
				  AND kind = 'computer.state.reported'
				  AND pos <= ?
				  AND pos < ?
				  AND seq < ?
				  AND (? = 0 OR pos < ?)`, StreamHost, hostCutoff, maxPos, maxHostSeq, hostJournalPos, hostJournalPos)
			if derr != nil {
				return fmt.Errorf("runtime: prune host events: %w", derr)
			}
			if n, rerr := res.RowsAffected(); rerr == nil {
				hostPruned = n
			}
		}

		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return systemPruned, hostPruned, nil
}

// Maintain prunes bounded high-frequency audit events and truncates the WAL.
func (s *Store) Maintain(ctx context.Context) (MaintenanceReport, error) {
	var rep MaintenanceReport
	sysPruned, hostPruned, err := s.PruneHighVolumeEvents(ctx)
	if err != nil {
		return rep, err
	}
	rep.PrunedSystemEvents = sysPruned
	rep.PrunedHostEvents = hostPruned
	wal, err := s.CheckpointWAL(ctx)
	if err != nil {
		return rep, err
	}
	rep.WAL = wal
	return rep, nil
}
