package db

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/idgen"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb/pkg/meta"
	"github.com/eegdb/eegdb/pkg/sstable"
)

// CreateStudy creates a study, assigning an ID when one is not supplied.
func (db *Database) CreateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	return db.createStudy(ctx, study)
}

func (db *Database) createStudy(ctx context.Context, study *domain.Study) error {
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
	if err := db.store.Create(ctx, study); err != nil {
		db.logger.Error("create study failed", "study_id", study.StudyID, "err", err)
		return fmt.Errorf("store study: %w", err)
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
func (db *Database) GetStudy(ctx context.Context, studyID string) (*domain.Study, error) {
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
func (db *Database) UpdateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if err := db.store.UpdateCatalog(ctx, study); err != nil {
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
func (db *Database) DeleteStudy(ctx context.Context, studyID string) error {
	return db.DeleteStudyWithAuditDetail(ctx, studyID, nil)
}

// DeleteStudyWithAuditDetail deletes a study with extra audit context.
func (db *Database) DeleteStudyWithAuditDetail(ctx context.Context, studyID string, detail map[string]interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.Lock()
	defer db.opMu.Unlock()
	study, err := db.store.Get(ctx, studyID)
	if err == nil {
		if err := db.FlushMemTable(ctx, studyID); err != nil {
			db.logger.Error("flush before delete failed", "study_id", studyID, "err", err)
			return fmt.Errorf("flush before delete: %w", err)
		}
	}
	candidate, err := db.store.PrepareStudyDeletion(ctx, studyID, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := db.finishStudyDeletion(ctx, candidate); err != nil {
		return err
	}
	study = candidate.Study
	sstableCount := len(study.SSTableFiles)
	var sourceHash string
	if study.SourceFile != nil {
		sourceHash = study.SourceFile.SHA256
	}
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

func (db *Database) finishStudyDeletion(ctx context.Context, candidate *meta.DeletionCandidate) error {
	studyID := candidate.Study.StudyID
	db.memtables.DropStudy(studyID)
	if db.ringbuf != nil {
		db.ringbuf.DropStudy(studyID)
	}
	if db.wal != nil {
		if err := db.wal.RemoveStudy(studyID); err != nil {
			return fmt.Errorf("remove study WAL: %w", err)
		}
	}
	for _, ref := range candidate.Study.SSTableFiles {
		if ref.FilePath == "" {
			continue
		}
		if _, err := os.Stat(ref.FilePath); err == nil {
			if err := sstable.MarkTombstone(ref.FilePath); err != nil {
				db.logger.Warn("defer deleted sstable tombstone to gc", "study_id", studyID, "path", ref.FilePath, "err", err)
			}
		} else if !os.IsNotExist(err) {
			db.logger.Warn("stat deleted sstable failed", "study_id", studyID, "path", ref.FilePath, "err", err)
		}
	}
	if err := db.store.MarkStudyGCPending(ctx, studyID); err != nil {
		return err
	}
	return db.store.FinalizeStudyDeletions(ctx)
}

func (db *Database) resumeStudyDeletions(ctx context.Context) error {
	candidates, err := db.store.ListStudyDeletions(ctx)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if err := db.finishStudyDeletion(ctx, candidate); err != nil {
			return fmt.Errorf("resume study deletion %s: %w", candidate.Study.StudyID, err)
		}
	}
	return nil
}

// FindStudies finds studies by attributes.
func (db *Database) FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error) {
	defer logging.StartTimer(db.logger, "find_studies", "attrs", attrs)()
	ids, err := db.index.FindStudies(ctx, attrs)
	if err != nil {
		return nil, err
	}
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
func (db *Database) ListStudies(ctx context.Context) ([]string, error) {
	return db.store.List(ctx)
}
