package db

import (
	"fmt"
	"os"
	"time"
)

func (db *DB) startBackgroundGC(interval time.Duration) {
	db.gcWg.Add(1)
	go func() {
		defer db.gcWg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		db.logger.Info("background storage GC started", "interval", interval, "grace", db.opts.GCGracePeriod)
		for {
			select {
			case <-ticker.C:
				if err := db.RunStorageGC(); err != nil {
					db.logger.Warn("storage GC failed", "err", err)
				}
			case <-db.gcStop:
				db.logger.Info("background storage GC stopped")
				return
			}
		}
	}()
}

func (db *DB) stopBackgroundGC() {
	db.gcOnce.Do(func() { close(db.gcStop) })
	db.gcWg.Wait()
}

// RunStorageGC removes tombstoned SSTable files whose grace period has elapsed.
func (db *DB) RunStorageGC() error {
	cutoff := time.Now().UTC().Add(-db.opts.GCGracePeriod)
	paths, err := db.store.ListPendingGCBefore(cutoff)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			db.logger.Warn("remove sstable failed", "path", path, "err", err)
			continue
		}
		if err := db.store.DequeueGC(path); err != nil {
			return fmt.Errorf("dequeue gc %s: %w", path, err)
		}
		db.logger.Debug("sstable physically removed", "path", path)
	}
	return nil
}
