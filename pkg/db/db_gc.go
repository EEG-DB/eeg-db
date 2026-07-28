package db

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/sstable"
)

func (db *Database) startBackgroundGC(interval time.Duration) {
	db.background.gc.wg.Add(1)
	go func() {
		defer db.background.gc.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		db.logger.Info("background storage GC started", "interval", interval, "grace", db.opts.GCGracePeriod)
		for {
			select {
			case <-ticker.C:
				if err := db.maintenance.RunStorageGC(context.Background()); err != nil {
					db.logger.Warn("storage GC failed", "err", err)
				}
				if err := db.maintenance.RunRetentionPolicy(context.Background()); err != nil {
					db.logger.Warn("retention policy failed", "err", err)
				}
			case <-db.background.gc.stop:
				db.logger.Info("background storage GC stopped")
				return
			}
		}
	}()
}

func (db *Database) stopBackgroundGC() {
	db.background.gc.stopAndWait()
}

// RunStorageGC removes tombstoned SSTable files whose grace period has elapsed.
func (m *Maintenance) RunStorageGC(ctx context.Context) error {
	db := m.database
	cutoff := time.Now().UTC().Add(-db.opts.GCGracePeriod)
	paths, err := db.store.ListPendingGCBefore(ctx, cutoff)
	if err != nil {
		return err
	}
	for _, path := range paths {
		tombstoned, err := sstable.IsTombstone(path)
		if err != nil {
			if os.IsNotExist(err) {
				if err := db.store.DequeueGC(ctx, path); err != nil {
					return fmt.Errorf("dequeue missing gc %s: %w", path, err)
				}
				continue
			}
			db.logger.Warn("check sstable tombstone failed", "path", path, "err", err)
			continue
		}
		if !tombstoned {
			retired, err := db.store.IsSSTableRetired(ctx, path)
			if err != nil {
				return err
			}
			if !retired {
				db.logger.Warn("skip gc for active sstable", "path", path)
				continue
			}
			if err := sstable.MarkTombstone(path); err != nil {
				db.logger.Warn("mark pending gc sstable tombstone failed", "path", path, "err", err)
				continue
			}
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			db.logger.Warn("remove sstable failed", "path", path, "err", err)
			continue
		}
		if err := db.store.DequeueGC(ctx, path); err != nil {
			return fmt.Errorf("dequeue gc %s: %w", path, err)
		}
		db.logger.Debug("sstable physically removed", "path", path)
	}
	return db.store.FinalizeStudyDeletions(ctx)
}
