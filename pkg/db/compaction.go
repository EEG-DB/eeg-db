package db

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/engine/compaction"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// CompactStudy merges eligible SSTables for one study.
func (m *Maintenance) CompactStudy(ctx context.Context, studyID string) error {
	db := m.database
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.compactStudyAtLevel(ctx, studyID, compaction.CompactStudyL0); err != nil {
		return err
	}
	return db.compactStudyAtLevel(ctx, studyID, compaction.CompactStudyL1)
}

func (db *Database) compactStudyAtLevel(ctx context.Context, studyID string, compactFn func(*domain.Study, string, eegcodec.BlockCodec) (string, domain.SSTableRef, []string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		return err
	}
	outPath, newRef, removed, err := compactFn(study, filepath.Join(db.dataDir, "sstables"), db.opts.CompactBlockCodec)
	if err != nil {
		return err
	}
	if outPath == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range study.SSTableFiles {
		for _, p := range removed {
			if study.SSTableFiles[i].FilePath == p {
				study.SSTableFiles[i].Tombstone = true
			}
		}
	}
	study.SSTableFiles = append(study.SSTableFiles, newRef)
	refIdx := len(study.SSTableFiles) - 1
	if err := db.maybeOffloadSSTable(ctx, studyID, &study.SSTableFiles[refIdx]); err != nil {
		return err
	}
	if err := db.store.Update(ctx, study); err != nil {
		return err
	}
	deletedAt := time.Now().UTC()
	for _, p := range removed {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := sstable.MarkTombstone(p); err != nil {
			return fmt.Errorf("tombstone compacted sstable %s: %w", p, err)
		}
		if err := db.store.EnqueueGC(ctx, p, deletedAt); err != nil {
			return fmt.Errorf("enqueue compacted sstable gc %s: %w", p, err)
		}
	}
	return nil
}

// ImportEDFResume continues a paused EDF import job.
