package meta

import (
	"context"
	"fmt"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
)

// RecoveryStudy contains only metadata required to rebuild in-memory state.
type RecoveryStudy struct {
	StudyID  string
	Channels []domain.ChannelDef
}

// StorageStats is an aggregate projection over SSTable references.
type StorageStats struct {
	Referenced  int
	Tombstoned  int
	RemoteOnly  int
	ActiveBytes int64
}

// ListStudiesBefore returns active study IDs created before cutoff.
func (s *Store) ListStudiesBefore(ctx context.Context, cutoff time.Time) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
		SELECT study_id
		FROM studies
		WHERE deletion_state = ? AND created_at < ?
		ORDER BY created_at, study_id`,
		DeletionActive, cutoff.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return nil, fmt.Errorf("list retention candidates: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListRecoveryStudies loads active study IDs and channels in two queries.
func (s *Store) ListRecoveryStudies(ctx context.Context) ([]RecoveryStudy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `
		SELECT study_id
		FROM studies
		WHERE deletion_state = ?
		ORDER BY created_at, study_id`, DeletionActive)
	if err != nil {
		return nil, fmt.Errorf("list recovery studies: %w", err)
	}
	var studies []RecoveryStudy
	index := make(map[string]int)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		index[id] = len(studies)
		studies = append(studies, RecoveryStudy{StudyID: id})
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
		SELECT c.study_id, c.label, c.type, c.unit, c.channel_id, c.data_type,
		       c.sample_rate, c.samples_per_record, c.physical_min, c.physical_max,
		       c.digital_min, c.digital_max, c.scale_factor, c.offset,
		       c.transducer, c.prefilter
		FROM study_channels c
		JOIN studies s ON s.study_id = c.study_id
		WHERE s.deletion_state = ?
		ORDER BY c.study_id, c.channel_id, c.id`, DeletionActive)
	if err != nil {
		return nil, fmt.Errorf("list recovery channels: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var studyID string
		var channel domain.ChannelDef
		if err := rows.Scan(
			&studyID, &channel.Label, &channel.Type, &channel.Unit,
			&channel.ChannelID, &channel.DataType, &channel.SampleRate,
			&channel.SamplesPerRecord, &channel.PhysicalMin, &channel.PhysicalMax,
			&channel.DigitalMin, &channel.DigitalMax, &channel.ScaleFactor,
			&channel.Offset, &channel.Transducer, &channel.Prefilter,
		); err != nil {
			return nil, err
		}
		if position, ok := index[studyID]; ok {
			studies[position].Channels = append(studies[position].Channels, channel)
		}
	}
	return studies, rows.Err()
}

// SSTableStats returns aggregate storage-reference statistics.
func (s *Store) SSTableStats(ctx context.Context) (StorageStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var stats StorageStats
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN tombstone = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone != 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone = 0 AND remote_key != '' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone = 0 THEN data_size ELSE 0 END), 0)
		FROM study_sstable_files`,
	).Scan(&stats.Referenced, &stats.Tombstoned, &stats.RemoteOnly, &stats.ActiveBytes)
	if err != nil {
		return StorageStats{}, fmt.Errorf("aggregate sstable stats: %w", err)
	}
	return stats, nil
}
