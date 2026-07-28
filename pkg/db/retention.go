package db

import (
	"context"
	"fmt"
	"time"
)

func (db *Database) ensureEventIndex() error {
	ctx := context.Background()
	studies, err := db.store.GetAll(ctx)
	if err != nil {
		return err
	}
	for _, s := range studies {
		if len(s.Events) == 0 {
			continue
		}
		var count int
		if err := db.store.Database().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM study_events WHERE study_id = ?`, s.StudyID,
		).Scan(&count); err != nil {
			return fmt.Errorf("count events for %s: %w", s.StudyID, err)
		}
		if count == len(s.Events) {
			continue
		}
		if err := db.eventIndex.ReplaceStudyEvents(ctx, s.StudyID, s.Events); err != nil {
			return err
		}
	}
	return nil
}

// RunRetentionPolicy deletes studies older than RetentionDays.
func (m *Maintenance) RunRetentionPolicy(ctx context.Context) error {
	db := m.database
	if db.opts.RetentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -db.opts.RetentionDays)
	var expired []string
	studies, err := db.store.GetAll(ctx)
	if err != nil {
		return err
	}
	for _, study := range studies {
		if study.CreatedAt.Before(cutoff) {
			expired = append(expired, study.StudyID)
		}
	}
	for _, studyID := range expired {
		if err := db.DeleteStudy(ctx, studyID); err != nil {
			db.logger.Warn("retention delete failed", "study_id", studyID, "err", err)
			continue
		}
		db.runtime.Audit("retention_delete", studyID, nil)
	}
	return nil
}
