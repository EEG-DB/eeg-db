package meta

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

const studyLevelChannelKey int64 = -1

// AddQualityAnnotation stores a single quality annotation and refreshes
// rollups for the affected study.
func (s *Store) AddQualityAnnotation(annotation common.QualityAnnotation) (common.QualityAnnotation, error) {
	if annotation.StudyID == "" {
		return common.QualityAnnotation{}, fmt.Errorf("study ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return common.QualityAnnotation{}, err
	}
	defer tx.Rollback()

	stored, err := insertQualityAnnotationTx(tx, annotation)
	if err != nil {
		return common.QualityAnnotation{}, err
	}
	if err := rebuildQualitySummariesTx(tx, annotation.StudyID, annotation.Algorithm, annotation.AlgorithmVersion); err != nil {
		return common.QualityAnnotation{}, err
	}
	return stored, tx.Commit()
}

// ReplaceAutoQualityAnnotations replaces automatic detector output for a study
// and algorithm version. Manual and imported annotations are preserved.
func (s *Store) ReplaceAutoQualityAnnotations(studyID, algorithm, version string, annotations []common.QualityAnnotation) error {
	if studyID == "" {
		return fmt.Errorf("study ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		`DELETE FROM quality_annotations WHERE study_id = ? AND source = ? AND algorithm = ? AND algorithm_version = ?`,
		studyID, common.QualitySourceAuto, algorithm, version,
	); err != nil {
		return fmt.Errorf("delete previous quality annotations: %w", err)
	}
	for _, annotation := range annotations {
		annotation.StudyID = studyID
		annotation.Source = common.QualitySourceAuto
		annotation.Algorithm = algorithm
		annotation.AlgorithmVersion = version
		if _, err := insertQualityAnnotationTx(tx, annotation); err != nil {
			return err
		}
	}
	if err := rebuildQualitySummariesTx(tx, studyID, algorithm, version); err != nil {
		return err
	}
	return tx.Commit()
}

// QueryQualityAnnotations returns quality annotations matching the filter.
func (s *Store) QueryQualityAnnotations(filter common.QueryQualityFilter) ([]common.QualityAnnotation, error) {
	if filter.StudyID == "" {
		return nil, fmt.Errorf("study ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := `SELECT id, study_id, channel_id, start_index, end_index, start_time_us, end_time_us,
		type, severity, confidence, source, algorithm, algorithm_version, metrics_json,
		created_at, updated_at, reviewed_by, review_note
		FROM quality_annotations WHERE study_id = ?`
	args := []interface{}{filter.StudyID}
	if filter.ChannelID != nil {
		query += ` AND (channel_id = ? OR channel_id IS NULL)`
		args = append(args, *filter.ChannelID)
	}
	if filter.StartIndex != nil {
		query += ` AND end_index > ?`
		args = append(args, *filter.StartIndex)
	}
	if filter.EndIndex != nil {
		query += ` AND start_index < ?`
		args = append(args, *filter.EndIndex)
	}
	if filter.StartTimeUS != nil {
		query += ` AND end_time_us > ?`
		args = append(args, *filter.StartTimeUS)
	}
	if filter.EndTimeUS != nil {
		query += ` AND start_time_us < ?`
		args = append(args, *filter.EndTimeUS)
	}
	if filter.Type != "" {
		query += ` AND type = ?`
		args = append(args, filter.Type)
	}
	if filter.Severity != "" {
		query += ` AND severity = ?`
		args = append(args, filter.Severity)
	}
	if filter.Source != "" {
		query += ` AND source = ?`
		args = append(args, filter.Source)
	}
	query += ` ORDER BY start_index, channel_id, id`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []common.QualityAnnotation
	for rows.Next() {
		annotation, err := scanQualityAnnotation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, annotation)
	}
	return out, rows.Err()
}

// QualitySummaries returns study-level and channel-level quality rollups.
func (s *Store) QualitySummaries(studyID string) ([]common.QualitySummary, error) {
	if studyID == "" {
		return nil, fmt.Errorf("study ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.Query(`SELECT study_id, channel_id, annotation_count, bad_count, unusable_count,
		bad_sample_count, unusable_sample_count, worst_severity, last_quality_scan_at,
		algorithm, algorithm_version, updated_at
		FROM quality_summaries WHERE study_id = ? ORDER BY channel_id`, studyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []common.QualitySummary
	for rows.Next() {
		summary, err := scanQualitySummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, rows.Err()
}

// DeleteStudyQuality removes all quality metadata for a study.
func (s *Store) DeleteStudyQuality(studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM quality_annotations WHERE study_id = ?`, studyID)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM quality_summaries WHERE study_id = ?`, studyID)
	return err
}

func insertQualityAnnotationTx(tx *sql.Tx, annotation common.QualityAnnotation) (common.QualityAnnotation, error) {
	now := time.Now().UTC()
	if annotation.CreatedAt.IsZero() {
		annotation.CreatedAt = now
	}
	if annotation.UpdatedAt.IsZero() {
		annotation.UpdatedAt = annotation.CreatedAt
	}
	if annotation.Source == "" {
		annotation.Source = common.QualitySourceManual
	}
	if annotation.Severity == "" {
		annotation.Severity = common.QualitySeverityWarning
	}
	if annotation.Confidence == 0 {
		annotation.Confidence = 1
	}
	metrics := annotation.Metrics
	if metrics == nil {
		metrics = map[string]interface{}{}
	}
	metricsJSON, err := json.Marshal(metrics)
	if err != nil {
		return common.QualityAnnotation{}, fmt.Errorf("marshal quality metrics: %w", err)
	}

	var channel any
	if annotation.ChannelID != nil {
		channel = *annotation.ChannelID
	}
	res, err := tx.Exec(`INSERT INTO quality_annotations(
		study_id, channel_id, start_index, end_index, start_time_us, end_time_us,
		type, severity, confidence, source, algorithm, algorithm_version, metrics_json,
		created_at, updated_at, reviewed_by, review_note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		annotation.StudyID, channel, annotation.StartIndex, annotation.EndIndex,
		annotation.StartTimeUS, annotation.EndTimeUS, annotation.Type, annotation.Severity,
		annotation.Confidence, annotation.Source, annotation.Algorithm, annotation.AlgorithmVersion,
		string(metricsJSON), annotation.CreatedAt.Format(time.RFC3339Nano),
		annotation.UpdatedAt.Format(time.RFC3339Nano), annotation.ReviewedBy, annotation.ReviewNote,
	)
	if err != nil {
		return common.QualityAnnotation{}, fmt.Errorf("insert quality annotation: %w", err)
	}
	annotation.ID, _ = res.LastInsertId()
	return annotation, nil
}

func rebuildQualitySummariesTx(tx *sql.Tx, studyID, algorithm, version string) error {
	if _, err := tx.Exec(`DELETE FROM quality_summaries WHERE study_id = ?`, studyID); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT channel_id, severity, start_index, end_index FROM quality_annotations WHERE study_id = ?`, studyID)
	if err != nil {
		return err
	}
	defer rows.Close()

	summaries := map[int64]*common.QualitySummary{
		studyLevelChannelKey: {StudyID: studyID, Algorithm: algorithm, AlgorithmVersion: version},
	}
	for rows.Next() {
		var channel sql.NullInt64
		var severity string
		var startIndex, endIndex uint64
		if err := rows.Scan(&channel, &severity, &startIndex, &endIndex); err != nil {
			return err
		}
		keys := []int64{studyLevelChannelKey}
		if channel.Valid {
			keys = append(keys, channel.Int64)
		}
		for _, key := range keys {
			summary := summaries[key]
			if summary == nil {
				summary = &common.QualitySummary{StudyID: studyID, Algorithm: algorithm, AlgorithmVersion: version}
				if key != studyLevelChannelKey {
					ch := uint16(key)
					summary.ChannelID = &ch
				}
				summaries[key] = summary
			}
			var span uint64
			if endIndex >= startIndex {
				span = endIndex - startIndex
			}
			summary.AnnotationCount++
			if severityRank(severity) > severityRank(summary.WorstSeverity) {
				summary.WorstSeverity = severity
			}
			switch severity {
			case common.QualitySeverityBad:
				summary.BadCount++
				summary.BadSampleCount += span
			case common.QualitySeverityUnusable:
				summary.UnusableCount++
				summary.UnusableSampleCount += span
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for key, summary := range summaries {
		if summary.AnnotationCount == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO quality_summaries(
			study_id, channel_id, annotation_count, bad_count, unusable_count,
			bad_sample_count, unusable_sample_count, worst_severity, last_quality_scan_at,
			algorithm, algorithm_version, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			studyID, key, summary.AnnotationCount, summary.BadCount, summary.UnusableCount,
			summary.BadSampleCount, summary.UnusableSampleCount, summary.WorstSeverity, now,
			algorithm, version, now,
		); err != nil {
			return fmt.Errorf("insert quality summary: %w", err)
		}
	}
	return nil
}

func scanQualityAnnotation(rows interface {
	Scan(dest ...any) error
}) (common.QualityAnnotation, error) {
	var annotation common.QualityAnnotation
	var channel sql.NullInt64
	var metricsJSON, createdAt, updatedAt string
	if err := rows.Scan(
		&annotation.ID, &annotation.StudyID, &channel, &annotation.StartIndex, &annotation.EndIndex,
		&annotation.StartTimeUS, &annotation.EndTimeUS, &annotation.Type, &annotation.Severity,
		&annotation.Confidence, &annotation.Source, &annotation.Algorithm, &annotation.AlgorithmVersion,
		&metricsJSON, &createdAt, &updatedAt, &annotation.ReviewedBy, &annotation.ReviewNote,
	); err != nil {
		return common.QualityAnnotation{}, err
	}
	if channel.Valid {
		ch := uint16(channel.Int64)
		annotation.ChannelID = &ch
	}
	if metricsJSON != "" {
		_ = json.Unmarshal([]byte(metricsJSON), &annotation.Metrics)
	}
	annotation.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	annotation.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return annotation, nil
}

func scanQualitySummary(rows interface {
	Scan(dest ...any) error
}) (common.QualitySummary, error) {
	var summary common.QualitySummary
	var channel int64
	var lastScan, updatedAt string
	if err := rows.Scan(
		&summary.StudyID, &channel, &summary.AnnotationCount, &summary.BadCount,
		&summary.UnusableCount, &summary.BadSampleCount, &summary.UnusableSampleCount,
		&summary.WorstSeverity, &lastScan, &summary.Algorithm, &summary.AlgorithmVersion, &updatedAt,
	); err != nil {
		return common.QualitySummary{}, err
	}
	if channel != studyLevelChannelKey {
		ch := uint16(channel)
		summary.ChannelID = &ch
	}
	summary.LastQualityScanAt, _ = time.Parse(time.RFC3339Nano, lastScan)
	summary.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return summary, nil
}

func severityRank(severity string) int {
	switch severity {
	case common.QualitySeverityInfo:
		return 1
	case common.QualitySeverityWarning:
		return 2
	case common.QualitySeverityBad:
		return 3
	case common.QualitySeverityUnusable:
		return 4
	default:
		return 0
	}
}
