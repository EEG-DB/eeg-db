package db

import (
	"context"
	"fmt"
	"time"
)

// Audit records an operation in audit.log (no-op if logger disabled).
func (db *DB) Audit(action, studyID string, detail map[string]interface{}) {
	db.auditLog.Log(action, studyID, detail)
}

func (db *DB) ensureEventIndex() error {
	studies := db.store.GetAll()
	for _, s := range studies {
		if len(s.Events) == 0 {
			continue
		}
		var count int
		if err := db.store.DB().QueryRow(
			`SELECT COUNT(*) FROM study_events WHERE study_id = ?`, s.StudyID,
		).Scan(&count); err != nil {
			return fmt.Errorf("count events for %s: %w", s.StudyID, err)
		}
		if count == len(s.Events) {
			continue
		}
		if err := db.eventIndex.ReplaceStudyEvents(s.StudyID, s.Events); err != nil {
			return err
		}
	}
	return nil
}

// RunRetentionPolicy deletes studies older than RetentionDays.
func (db *DB) RunRetentionPolicy() error {
	if db.opts.RetentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -db.opts.RetentionDays)
	var expired []string
	for _, study := range db.store.GetAll() {
		if study.CreatedAt.Before(cutoff) {
			expired = append(expired, study.StudyID)
		}
	}
	for _, studyID := range expired {
		if err := db.DeleteStudy(context.Background(), studyID); err != nil {
			db.logger.Warn("retention delete failed", "study_id", studyID, "err", err)
			continue
		}
		db.auditLog.Log("retention_delete", studyID, nil)
	}
	return nil
}
