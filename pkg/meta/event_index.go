package meta

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
)

// EventIndex provides time/code filtered event lookup in SQLite.
type EventIndex struct {
	db *sql.DB
}

// NewEventIndex creates an event index on the given database.
func NewEventIndex(db *sql.DB) *EventIndex {
	return &EventIndex{db: db}
}

// ReplaceStudyEvents rebuilds index rows for a study.
func (idx *EventIndex) ReplaceStudyEvents(studyID string, events []domain.Event) error {
	tx, err := idx.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM study_events WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("clear study events: %w", err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO study_events(
			study_id, onset_us, channel_id, code, duration_us, description,
			event_id, event_type, trial_id, source, confidence, attributes_json
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, e := range events {
		e = e.Normalize()
		attrsJSON := "{}"
		if len(e.Attributes) > 0 {
			b, err := json.Marshal(e.Attributes)
			if err != nil {
				return fmt.Errorf("marshal event attributes: %w", err)
			}
			attrsJSON = string(b)
		}
		if _, err := stmt.Exec(
			studyID, e.Onset, e.ChannelID, e.Code, e.Duration, e.Description,
			e.EventID, e.Type, e.TrialID, e.Source, e.Confidence, attrsJSON,
		); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
	}
	return tx.Commit()
}

// DeleteStudy removes all indexed events for a study.
func (idx *EventIndex) DeleteStudy(studyID string) error {
	_, err := idx.db.Exec(`DELETE FROM study_events WHERE study_id = ?`, studyID)
	return err
}

// Query returns events matching filter using indexed lookup.
func (idx *EventIndex) Query(studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	query := `
		SELECT onset_us, channel_id, code, duration_us, description,
		       event_id, event_type, trial_id, source, confidence, attributes_json
		FROM study_events WHERE study_id = ?`
	args := []interface{}{studyID}

	if filter.StartUS > 0 {
		query += ` AND onset_us >= ?`
		args = append(args, filter.StartUS)
	}
	if filter.EndUS > 0 {
		query += ` AND onset_us <= ?`
		args = append(args, filter.EndUS)
	}
	if filter.ChannelID != nil {
		query += ` AND channel_id = ?`
		args = append(args, *filter.ChannelID)
	}
	if filter.CodePrefix != "" {
		query += ` AND code LIKE ?`
		args = append(args, filter.CodePrefix+"%")
	}
	if filter.Type != "" {
		query += ` AND event_type = ?`
		args = append(args, filter.Type)
	}
	if filter.TrialID != "" {
		query += ` AND trial_id = ?`
		args = append(args, filter.TrialID)
	}
	if filter.Source != "" {
		query += ` AND source = ?`
		args = append(args, filter.Source)
	}
	query += ` ORDER BY onset_us`

	rows, err := idx.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Event
	for rows.Next() {
		var e domain.Event
		var attrsJSON string
		if err := rows.Scan(
			&e.Onset, &e.ChannelID, &e.Code, &e.Duration, &e.Description,
			&e.EventID, &e.Type, &e.TrialID, &e.Source, &e.Confidence, &attrsJSON,
		); err != nil {
			return nil, err
		}
		if attrsJSON != "" && attrsJSON != "{}" {
			if err := json.Unmarshal([]byte(attrsJSON), &e.Attributes); err != nil {
				return nil, fmt.Errorf("unmarshal event attributes: %w", err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RebuildAll indexes events for every study (startup / migration).
func (idx *EventIndex) RebuildAll(studies []*domain.Study) error {
	for _, s := range studies {
		if len(s.Events) == 0 {
			continue
		}
		if err := idx.ReplaceStudyEvents(s.StudyID, s.Events); err != nil {
			return err
		}
	}
	return nil
}
