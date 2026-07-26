package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/idgen"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// CreateStudy creates a study, assigning an ID when one is not supplied.
func (db *DB) CreateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	return db.createStudy(ctx, study)
}

func (db *DB) createStudy(ctx context.Context, study *domain.Study) error {
	if study.StudyID == "" {
		studyID, err := idgen.GenerateStudyID()
		if err != nil {
			db.logger.Error("generate study ID failed", "err", err)
			return fmt.Errorf("generate study ID: %w", err)
		}
		study.StudyID = studyID
	}
	if study.CreatedAt.IsZero() {
		study.CreatedAt = time.Now().UTC()
	}
	if err := db.store.CreateWithIndex(ctx, study, db.index); err != nil {
		db.logger.Error("create study failed", "study_id", study.StudyID, "err", err)
		return fmt.Errorf("store study: %w", err)
	}
	if len(study.Events) > 0 {
		if err := db.eventIndex.ReplaceStudyEvents(ctx, study.StudyID, study.Events); err != nil {
			return fmt.Errorf("index events: %w", err)
		}
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	if db.ringbuf != nil && len(study.Channels) > 0 {
		ids := make([]uint16, len(study.Channels))
		for i, ch := range study.Channels {
			ids[i] = ch.ChannelID
		}
		db.ringbuf.RegisterStudy(study.StudyID, ids)
	}
	db.logger.Info("study created", "study_id", study.StudyID)
	detail := map[string]interface{}{"channels": len(study.Channels)}
	if study.SourceFile != nil {
		detail["source_uri"] = study.SourceFile.SourceURI
		detail["original_name"] = study.SourceFile.OriginalName
		detail["sha256"] = study.SourceFile.SHA256
		detail["size_bytes"] = study.SourceFile.SizeBytes
		detail["imported_by"] = study.SourceFile.ImportedBy
		detail["software_version"] = study.SourceFile.SoftwareVersion
		detail["format"] = study.SourceFile.Format
	}
	db.runtime.Audit("create_study", study.StudyID, detail)
	return nil
}

// GetStudy retrieves a study by ID.
func (db *DB) GetStudy(ctx context.Context, studyID string) (*domain.Study, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		db.logger.Warn("get study failed", "study_id", studyID, "err", err)
		return nil, err
	}
	db.logger.Debug("study retrieved", "study_id", studyID)
	return study, nil
}

// UpdateStudy updates a study.
func (db *DB) UpdateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if err := db.store.UpdateWithIndex(ctx, study, db.index); err != nil {
		db.logger.Error("update study failed", "study_id", study.StudyID, "err", err)
		return err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	db.logger.Info("study updated", "study_id", study.StudyID)
	return nil
}

// DeleteStudy logically deletes a study and schedules physical cleanup.
func (db *DB) DeleteStudy(ctx context.Context, studyID string) error {
	return db.DeleteStudyWithAuditDetail(ctx, studyID, nil)
}

// DeleteStudyWithAuditDetail deletes a study with extra audit context.
func (db *DB) DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	study, err := db.store.Get(ctx, studyID)
	sstableCount := 0
	var sourceHash string
	if err == nil {
		sstableCount = len(study.SSTableFiles)
		if study.SourceFile != nil {
			sourceHash = study.SourceFile.SHA256
		}
		if err := db.FlushMemTable(ctx, studyID); err != nil {
			db.logger.Error("flush before delete failed", "study_id", studyID, "err", err)
			return fmt.Errorf("flush before delete: %w", err)
		}
		study, err = db.store.Get(ctx, studyID)
		if err != nil {
			return err
		}
		deletedAt := time.Now().UTC()
		for _, ref := range study.SSTableFiles {
			if ref.FilePath == "" {
				continue
			}
			if _, statErr := os.Stat(ref.FilePath); statErr == nil {
				if err := sstable.MarkTombstone(ref.FilePath); err != nil {
					db.logger.Error("tombstone sstable failed", "study_id", studyID, "path", ref.FilePath, "err", err)
					return fmt.Errorf("tombstone sstable: %w", err)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("stat sstable: %w", statErr)
			}
			if err := db.store.EnqueueGC(ctx, ref.FilePath, deletedAt); err != nil {
				return fmt.Errorf("enqueue gc: %w", err)
			}
		}
	}
	db.memtables.DropStudy(studyID)
	if db.ringbuf != nil {
		db.ringbuf.DropStudy(studyID)
	}
	if db.wal != nil {
		if err := db.wal.RemoveStudy(studyID); err != nil {
			db.logger.Error("remove wal failed", "study_id", studyID, "err", err)
			return fmt.Errorf("remove wal: %w", err)
		}
	}
	if err := db.store.DeleteWithIndex(ctx, studyID, db.index); err != nil {
		db.logger.Error("delete study failed", "study_id", studyID, "err", err)
		return err
	}
	_ = db.eventIndex.DeleteStudy(ctx, studyID)
	db.logger.Info("study deleted", "study_id", studyID)
	auditDetail := map[string]interface{}{"sstable_count": sstableCount}
	if sourceHash != "" {
		auditDetail["source_sha256"] = sourceHash
	}
	for key, value := range detail {
		auditDetail[key] = value
	}
	db.runtime.Audit("delete_study", studyID, auditDetail)
	return nil
}

// FindStudies finds studies by attributes.
func (db *DB) FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error) {
	defer logging.StartTimer(db.logger, "find_studies", "attrs", attrs)()
	ids := db.index.FindStudies(ctx, attrs)
	studies := make([]*domain.Study, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if study, err := db.store.Get(ctx, id); err == nil {
			studies = append(studies, study)
		}
	}
	return studies, nil
}

// ListStudies returns all study IDs.
func (db *DB) ListStudies(ctx context.Context) []string {
	return db.store.List(ctx)
}
