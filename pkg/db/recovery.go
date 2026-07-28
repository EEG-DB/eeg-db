package db

import (
	"context"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// recoverAllStudies recovers WAL data for all existing studies.
func (db *Database) recoverAllStudies() error {
	studies, err := db.store.GetAll(context.Background())
	if err != nil {
		return err
	}
	if len(studies) == 0 {
		return nil
	}
	dbLog.Info("recovering WAL", "study_count", len(studies))
	for _, study := range studies {
		if len(study.Channels) > 0 {
			db.memtables.SetStudyChannels(study.StudyID, study.Channels)
			if db.ringbuf != nil {
				ids := make([]uint16, len(study.Channels))
				for i, ch := range study.Channels {
					ids[i] = ch.ChannelID
				}
				db.ringbuf.RegisterStudy(study.StudyID, ids)
			}
		}
		if err := db.memtables.Recover(study.StudyID, study.Channels); err != nil {
			dbLog.Warn("recover study failed", "study_id", study.StudyID, "err", err)
		}
	}
	return nil
}

// onMemTableFlushed records the SSTable created by a memtable flush.
func (db *Database) onMemTableFlushed(studyID string, path string) error {
	ctx := context.Background()
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		dbLog.Error("flush callback: study not found, SSTable metadata not updated", "study_id", studyID, "path", path, "err", err)
		return err
	}

	ref := domain.SSTableRef{FilePath: path, Level: 0, CreatedAt: time.Now().UTC()}
	if reader, err := sstable.NewReader(path); err == nil {
		header := reader.Header()
		ref.IndexRange = domain.IndexRange{Start: header.MinIndex, End: header.MaxIndex}
		ref.NumBlocks = reader.BlockCount()
		reader.Close()
	}
	if fi, err := os.Stat(path); err == nil {
		ref.DataSize = fi.Size()
	}

	study.SSTableFiles = append(study.SSTableFiles, ref)
	if ref.IndexRange.End > study.EndIndex {
		study.EndIndex = ref.IndexRange.End
	}
	if study.NumSamples < int64(ref.IndexRange.End) {
		study.NumSamples = int64(ref.IndexRange.End)
	}
	if err := db.store.Update(ctx, study); err != nil {
		dbLog.Error("flush callback: update study failed", "study_id", studyID, "err", err)
		return err
	}
	dbLog.Info("flush callback: updated study", "study_id", studyID, "sstable_path", path)
	return nil
}
