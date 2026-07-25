package db

import (
	"fmt"
	"path/filepath"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/engine/compaction"
	"github.com/eegdb/eegdb/pkg/sstable"
)

func (db *DB) CompactStudy(studyID string) error {
	db.opMu.RLock()
	defer db.opMu.RUnlock()

	if err := db.compactStudyAtLevel(studyID, compaction.CompactStudyL0); err != nil {
		return err
	}
	return db.compactStudyAtLevel(studyID, compaction.CompactStudyL1)
}

func (db *DB) compactStudyAtLevel(studyID string, compactFn func(*common.Study, string, eegcodec.BlockCodec) (string, common.SSTableRef, []string, error)) error {
	study, err := db.store.Get(studyID)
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
	for i := range study.SSTableFiles {
		for _, p := range removed {
			if study.SSTableFiles[i].FilePath == p {
				study.SSTableFiles[i].Tombstone = true
			}
		}
	}
	study.SSTableFiles = append(study.SSTableFiles, newRef)
	refIdx := len(study.SSTableFiles) - 1
	if err := db.maybeOffloadSSTable(studyID, &study.SSTableFiles[refIdx]); err != nil {
		return err
	}
	if err := db.store.Update(study); err != nil {
		return err
	}
	deletedAt := time.Now().UTC()
	for _, p := range removed {
		if err := sstable.MarkTombstone(p); err != nil {
			return fmt.Errorf("tombstone compacted sstable %s: %w", p, err)
		}
		if err := db.store.EnqueueGC(p, deletedAt); err != nil {
			return fmt.Errorf("enqueue compacted sstable gc %s: %w", p, err)
		}
	}
	return nil
}

// ImportEDFResume continues a paused EDF import job.
