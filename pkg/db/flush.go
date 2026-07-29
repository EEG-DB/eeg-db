package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/logging"
)

// FlushMemTable flushes a study's memtable to SSTable.
func (db *Database) FlushMemTable(ctx context.Context, studyID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer logging.StartTimer(db.logger, "flush_memtable", "study_id", studyID)()

	if db.ringbuf != nil {
		if err := db.ringbuf.Flush(studyID); err != nil {
			return fmt.Errorf("ringbuf flush: %w", err)
		}
	}

	db.logger.Info("flushing memtable", "study_id", studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	path, err := db.memtables.Flush(studyID, manifest.Channels, func(studyID string, path string) error {
		return db.onMemTableFlushed(studyID, path)
	})
	if err != nil {
		db.logger.Error("flush memtable failed", "study_id", studyID, "err", err)
		return fmt.Errorf("flush memtable: %w", err)
	}
	if path != "" {
		db.logger.Info("memtable flushed", "study_id", studyID, "path", path)
	} else {
		db.logger.Debug("memtable flush skipped (empty)", "study_id", studyID)
	}
	return nil
}
