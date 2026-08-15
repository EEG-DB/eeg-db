package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/engine/compaction"
	"github.com/eegdb/eegdb/pkg/sstable"
	"github.com/eegdb/eegdb/pkg/storage"
)

// CompactStudy merges eligible SSTables for one study.
func (m *Maintenance) CompactStudy(ctx context.Context, studyID string) error {
	studyLock := m.compactionLock(studyID)
	studyLock.Lock()
	defer studyLock.Unlock()

	m.operationMu.RLock()
	defer m.operationMu.RUnlock()

	initialManifest, err := m.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	compactL1 := activeFilesAtLevel(initialManifest.SSTableFiles, 1) > 0
	if err := m.compactStudyAtLevel(ctx, studyID, 0, compaction.CompactStudyL0FilesWithSegmentDuration); err != nil {
		return err
	}
	// Do not immediately re-compact a set of L1 parts produced from an otherwise
	// empty level. If L1 already contained data, let the normal eligibility check
	// include the newly compacted output so the existing promotion behavior stays
	// intact.
	if !compactL1 {
		return nil
	}
	return m.compactStudyAtLevel(ctx, studyID, 1, compaction.CompactStudyL1FilesWithSegmentDuration)
}

func (m *Maintenance) compactionLock(studyID string) *sync.Mutex {
	m.compactionMu.Lock()
	defer m.compactionMu.Unlock()
	if m.studyCompactionLocks == nil {
		m.studyCompactionLocks = make(map[string]*sync.Mutex)
	}
	if m.studyCompactionLocks[studyID] == nil {
		m.studyCompactionLocks[studyID] = &sync.Mutex{}
	}
	return m.studyCompactionLocks[studyID]
}

func activeFilesAtLevel(refs []domain.SSTableRef, level int) int {
	count := 0
	for _, ref := range refs {
		if !ref.Tombstone && ref.Level == level {
			count++
		}
	}
	return count
}

func (m *Maintenance) compactStudyAtLevel(ctx context.Context, studyID string, sourceLevel int, compactFn func(*storage.StudyRecord, string, eegcodec.BlockCodec, int64, float64) (compaction.Result, error)) error {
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
	codec := m.compactBlockCodec
	if sourceLevel >= 1 {
		codec = m.compactL2BlockCodec
	}
	result, err := compactFn(study, filepath.Join(m.dataDir, "sstables"), codec, m.compactionTargetFileSize, m.segmentDurationSec)
	if err != nil {
		return err
	}
	if len(result.NewRefs) == 0 {
		return nil
	}
	committed := false
	defer func() {
		if !committed {
			m.cleanupCompactionOutputs(result.NewRefs)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range result.NewRefs {
		if err := m.maybeOffload(ctx, studyID, &result.NewRefs[i]); err != nil {
			return err
		}
	}
	deletedAt := time.Now().UTC()
	if err := m.store.CommitCompactionFiles(ctx, studyID, result.NewRefs, result.Removed, deletedAt); err != nil {
		return err
	}
	committed = true
	for _, p := range result.Removed {
		if err := sstable.MarkTombstone(p); err != nil {
			m.logger.Warn("defer compacted sstable tombstone to gc", "path", p, "err", err)
		}
	}
	return nil
}

func (m *Maintenance) cleanupCompactionOutputs(refs []domain.SSTableRef) {
	for _, ref := range refs {
		if ref.RemoteKey != "" && m.deleteOffloaded != nil {
			if err := m.deleteOffloaded(context.Background(), ref.RemoteKey); err != nil {
				m.logger.Warn("remove unpublished cold sstable failed", "key", ref.RemoteKey, "err", err)
			}
		}
		if ref.FilePath != "" {
			if err := os.Remove(ref.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				m.logger.Warn("remove unpublished sstable failed", "path", ref.FilePath, "err", err)
			}
		}
	}
}

// ImportEDFResume continues a paused EDF import job.
