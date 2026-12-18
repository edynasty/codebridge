package daemon

import (
	"context"
	"time"
)

var (
	storeMaintenanceInitialDelay = 30 * time.Second
	storeMaintenanceInterval     = 15 * time.Minute
	storeMaintenanceTimeout      = 30 * time.Second
)

func (d *Daemon) startStoreMaintenance(parent context.Context) {
	if d.cfg.NativeFilesOnly {
		return
	}
	maintainer, ok := d.cfg.Store.(runtimeMaintenanceStore)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	d.maintenanceCancel = cancel
	d.maintenanceDone = done

	go func() {
		defer close(done)
		runOnce := func() {
			passCtx, passCancel := context.WithTimeout(ctx, storeMaintenanceTimeout)
			rep, err := maintainer.MaintainRuntimeStore(passCtx)
			passCancel()
			if err != nil {
				if ctx.Err() == nil {
					d.log.Warn("runtime store maintenance failed", "error", err.Error())
				}
				return
			}
			if rep.PrunedSystemEvents > 0 || rep.PrunedHostEvents > 0 || rep.CompactedToolCalls > 0 || rep.ReclaimedPages > 0 || rep.PrunedBackups > 0 || rep.WAL.Checkpointed > 0 {
				d.log.Info("runtime store maintenance completed",
					"pruned_system_events", rep.PrunedSystemEvents,
					"pruned_host_events", rep.PrunedHostEvents,
					"compacted_tool_calls", rep.CompactedToolCalls,
					"reclaimed_pages", rep.ReclaimedPages,
					"pruned_backups", rep.PrunedBackups,
					"wal_busy", rep.WAL.Busy,
					"wal_frames", rep.WAL.LogFrames,
					"wal_checkpointed", rep.WAL.Checkpointed,
				)
			}
		}

		if storeMaintenanceInitialDelay > 0 {
			timer := time.NewTimer(storeMaintenanceInitialDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		runOnce()

		if storeMaintenanceInterval <= 0 {
			return
		}
		ticker := time.NewTicker(storeMaintenanceInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOnce()
			}
		}
	}()
}
