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

	// MaxFullDetailToolCalls keeps full args_json and result_summary bodies for
	// the newest N tool call records; older rows are compacted to previews while
	// preserving all numeric telemetry (bytes, token estimates, duration, status).
	MaxFullDetailToolCalls = 500

	// CompactToolCallPreviewBytes bounds the retained preview body for compacted
	// historical mcp_tool_calls rows beyond MaxFullDetailToolCalls.
	CompactToolCallPreviewBytes = 512

	// CompactToolCallTriggerBytes skips compacting rows already short enough.
	CompactToolCallTriggerBytes = 1024

	// compactToolCallBatchLimit bounds work per maintenance tick.
	compactToolCallBatchLimit = 1000

	// freelistVacuumUpgradeThreshold triggers a one-time switch from
	// auto_vacuum=NONE to INCREMENTAL + VACUUM when >= 8 MiB of dead pages exist.
	freelistVacuumUpgradeThreshold = 2048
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
	CompactedToolCalls int64
	ReclaimedPages     int64
	PrunedBackups      int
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

// CompactOldToolCalls shrinks oversized args_json and result_summary payloads on
// historical mcp_tool_calls rows older than the newest MaxFullDetailToolCalls
// entries while keeping all byte/token/duration/status telemetry intact.
func (s *Store) CompactOldToolCalls(ctx context.Context) (int64, error) {
	return s.compactOldToolCalls(ctx, MaxFullDetailToolCalls, CompactToolCallPreviewBytes, compactToolCallBatchLimit)
}

func (s *Store) compactOldToolCalls(ctx context.Context, keepFull, previewBytes, batchLimit int) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errNoStore
	}
	if keepFull < 1 {
		keepFull = 1
	}
	if previewBytes < 64 {
		previewBytes = 64
	}
	if batchLimit < 1 {
		batchLimit = 100
	}
	triggerBytes := max(previewBytes*2, CompactToolCallTriggerBytes)
	const suffix = "\n… [compacted]"

	var compacted int64
	err := s.UpdateContext(ctx, func(tx *Tx) error {
		var cutoffID int64
		err := tx.tx.QueryRowContext(ctx, `
			SELECT id FROM mcp_tool_calls
			ORDER BY id DESC
			LIMIT 1 OFFSET ?`, keepFull).Scan(&cutoffID)
		if errors.Is(err, sql.ErrNoRows) || cutoffID <= 0 {
			return nil
		}
		if err != nil {
			return fmt.Errorf("runtime: compact tool calls cutoff: %w", err)
		}

		rows, err := tx.tx.QueryContext(ctx, `
			SELECT id, args_json, args_truncated, result_summary, result_truncated
			FROM mcp_tool_calls
			WHERE id <= ?
			  AND (LENGTH(CAST(args_json AS BLOB)) > ? OR LENGTH(CAST(result_summary AS BLOB)) > ?)
			ORDER BY id ASC
			LIMIT ?`, cutoffID, triggerBytes, triggerBytes, batchLimit)
		if err != nil {
			return fmt.Errorf("runtime: compact tool calls select: %w", err)
		}
		type pendingRow struct {
			id              int64
			argsJSON        string
			argsTruncated   int
			resultSummary   string
			resultTruncated int
		}
		var pending []pendingRow
		for rows.Next() {
			var r pendingRow
			if scanErr := rows.Scan(&r.id, &r.argsJSON, &r.argsTruncated, &r.resultSummary, &r.resultTruncated); scanErr != nil {
				_ = rows.Close()
				return fmt.Errorf("runtime: compact tool calls scan: %w", scanErr)
			}
			pending = append(pending, r)
		}
		if closeErr := rows.Close(); closeErr != nil {
			return fmt.Errorf("runtime: compact tool calls close: %w", closeErr)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("runtime: compact tool calls iterate: %w", err)
		}
		if len(pending) == 0 {
			return nil
		}

		stmt, err := tx.tx.PrepareContext(ctx, `
			UPDATE mcp_tool_calls
			SET args_json = ?, args_truncated = ?, result_summary = ?, result_truncated = ?
			WHERE id = ?`)
		if err != nil {
			return fmt.Errorf("runtime: compact tool calls prepare: %w", err)
		}
		defer stmt.Close()

		for _, r := range pending {
			nextArgs := r.argsJSON
			nextArgsTrunc := r.argsTruncated
			if len(nextArgs) > triggerBytes {
				nextArgs = truncateUTF8Bytes(nextArgs, previewBytes) + suffix
				nextArgsTrunc = 1
			}
			nextRes := r.resultSummary
			nextResTrunc := r.resultTruncated
			if len(nextRes) > triggerBytes {
				nextRes = truncateUTF8Bytes(nextRes, previewBytes) + suffix
				nextResTrunc = 1
			}
			if _, err := stmt.ExecContext(ctx, nextArgs, nextArgsTrunc, nextRes, nextResTrunc, r.id); err != nil {
				return fmt.Errorf("runtime: compact tool calls update id=%d: %w", r.id, err)
			}
			compacted++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return compacted, nil
}

// ReclaimFreePages runs incremental_vacuum when auto_vacuum=INCREMENTAL is
// enabled, or performs a one-time transition to INCREMENTAL + VACUUM on legacy
// stores that have accumulated >= freelistVacuumUpgradeThreshold dead pages.
func (s *Store) ReclaimFreePages(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errNoStore
	}
	var autoVacuum, freelistBefore int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&autoVacuum); err != nil {
		return 0, fmt.Errorf("runtime: read auto_vacuum: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelistBefore); err != nil {
		return 0, fmt.Errorf("runtime: read freelist_count: %w", err)
	}
	if freelistBefore <= 0 {
		return 0, nil
	}

	switch autoVacuum {
	case 2: // INCREMENTAL
		if _, err := s.db.ExecContext(ctx, `PRAGMA incremental_vacuum(400)`); err != nil {
			return 0, fmt.Errorf("runtime: incremental_vacuum: %w", err)
		}
	case 0: // NONE — upgrade legacy DB once when substantial dead space accumulated
		if freelistBefore < freelistVacuumUpgradeThreshold {
			return 0, nil
		}
		if _, err := s.db.ExecContext(ctx, `PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
			return 0, fmt.Errorf("runtime: enable incremental auto_vacuum: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `VACUUM`); err != nil {
			return 0, fmt.Errorf("runtime: vacuum store: %w", err)
		}
	default:
		return 0, nil
	}

	var freelistAfter int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelistAfter); err != nil {
		return 0, nil
	}
	reclaimed := freelistBefore - freelistAfter
	if reclaimed < 0 {
		reclaimed = 0
	}
	return reclaimed, nil
}

// Maintain prunes bounded high-frequency audit events, compacts old tool call
// bodies, prunes stale migration backups, reclaims dead SQLite pages, and
// truncates the WAL.
func (s *Store) Maintain(ctx context.Context) (MaintenanceReport, error) {
	var rep MaintenanceReport
	sysPruned, hostPruned, err := s.PruneHighVolumeEvents(ctx)
	if err != nil {
		return rep, err
	}
	rep.PrunedSystemEvents = sysPruned
	rep.PrunedHostEvents = hostPruned

	compacted, err := s.CompactOldToolCalls(ctx)
	if err != nil {
		return rep, err
	}
	rep.CompactedToolCalls = compacted

	// Once the store is healthy at the current schema and running steady-state
	// maintenance, retaining the latest single pre-migration snapshot is enough
	// while migration-time prepare() still keeps 2 (failed + retry) backups.
	if prunedBackups, berr := s.pruneMigrationBackupsCount(1); berr == nil {
		rep.PrunedBackups = prunedBackups
	}

	if reclaimed, verr := s.ReclaimFreePages(ctx); verr == nil {
		rep.ReclaimedPages = reclaimed
	}

	wal, err := s.CheckpointWAL(ctx)
	if err != nil {
		return rep, err
	}
	rep.WAL = wal
	return rep, nil
}
