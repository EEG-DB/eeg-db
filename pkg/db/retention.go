package db

import (
	"context"
	"time"
)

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
