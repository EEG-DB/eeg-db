package db

import (
	"context"
	"path/filepath"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/engine/compaction"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/eegdb/eegdb/pkg/storage"
)

// CompactStudy merges eligible SSTables for one study.
func (m *Maintenance) CompactStudy(ctx context.Context, studyID string) error {
	m.operationMu.RLock()
	defer m.operationMu.RUnlock()

	if err := m.compactStudyAtLevel(ctx, studyID, 0, compaction.CompactStudyL0); err != nil {
		return err
	}
	return m.compactStudyAtLevel(ctx, studyID, 1, compaction.CompactStudyL1)
}

func (m *Maintenance) compactStudyAtLevel(ctx context.Context, studyID string, sourceLevel int, compactFn func(*storage.StudyRecord, string, eegcodec.BlockCodec) (string, domain.SSTableRef, []string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manifest, err := m.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	study := &storage.StudyRecord{
		Study:        &domain.Study{StudyID: studyID, Channels: manifest.Channels},
		SSTableFiles: append([]domain.SSTableRef(nil), manifest.SSTableFiles...),
	}
	for i := range study.SSTableFiles {
		ref := &study.SSTableFiles[i]
		if ref.Tombstone || ref.Level != sourceLevel {
			continue
		}
		path, localErr := m.ensureSSTableLocal(*ref)
		if localErr != nil {
			return localErr
		}
		ref.FilePath = path
	}
	outPath, newRef, removed, err := compactFn(study, filepath.Join(m.dataDir, "sstables"), m.compactBlockCodec)
	if err != nil {
		return err
	}
	if outPath == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.maybeOffload(ctx, studyID, &newRef); err != nil {
		return err
	}
	deletedAt := time.Now().UTC()
	if err := m.store.CommitCompaction(ctx, studyID, newRef, removed, deletedAt); err != nil {
		return err
	}
	for _, p := range removed {
		if err := sstable.MarkTombstone(p); err != nil {
			m.logger.Warn("defer compacted sstable tombstone to gc", "path", p, "err", err)
		}
	}
	return nil
}

// ImportEDFResume continues a paused EDF import job.
