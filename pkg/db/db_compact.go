package db

import (
	"time"
)

func (db *DB) startBackgroundCompaction(interval time.Duration) {
	db.compactWg.Add(1)
	go func() {
		defer db.compactWg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		db.logger.Info("background compaction started", "interval", interval)
		for {
			select {
			case <-ticker.C:
				if err := db.RunCompactionAll(); err != nil {
					db.logger.Warn("background compaction failed", "err", err)
				}
			case <-db.compactStop:
				db.logger.Info("background compaction stopped")
				return
			}
		}
	}()
}

func (db *DB) stopBackgroundCompaction() {
	db.compactOnce.Do(func() { close(db.compactStop) })
	db.compactWg.Wait()
}

// RunCompactionAll compacts L0 SSTables for every study that has multiple L0 files.
func (db *DB) RunCompactionAll() error {
	for _, studyID := range db.store.List() {
		if err := db.CompactStudy(studyID); err != nil {
			db.logger.Warn("compact study failed", "study_id", studyID, "err", err)
		}
	}
	return nil
}
