package db

import (
	"context"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/errdefs"
)

func (s *Events) AppendEvents(ctx context.Context, studyID string, events []domain.Event) error {
	db := s.database
	if err := ctx.Err(); err != nil {
		return err
	}
	events, err := domain.ValidateEvents(events)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	return db.store.AppendEvents(ctx, studyID, events)
}

// ReplaceEventsBySource replaces events for a study that match an exact source.
func (s *Events) ReplaceEventsBySource(ctx context.Context, studyID, source string, events []domain.Event) error {
	db := s.database
	if source == "" {
		return errdefs.InvalidArgument("source is required")
	}
	events, err := domain.ValidateEvents(events)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	return db.store.ReplaceEventsBySource(ctx, studyID, source, events)
}

// ReplaceEventsBySourceAlgorithm replaces automatic events matching source,
// algorithm, and algorithm_version attributes.
func (s *Events) ReplaceEventsBySourceAlgorithm(ctx context.Context, studyID, source, algorithm, version string, events []domain.Event) error {
	db := s.database
	if source == "" || algorithm == "" || version == "" {
		return errdefs.InvalidArgument("source, algorithm, and version are required")
	}
	events, err := domain.ValidateEvents(events)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	return db.store.ReplaceEventsBySourceAlgorithm(ctx, studyID, source, algorithm, version, events)
}

// QueryEvents returns study events matching filter.
func (s *Events) QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	db := s.database
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := db.store.Get(ctx, studyID); err != nil {
		return nil, err
	}
	filter.Type = strings.ToLower(strings.TrimSpace(filter.Type))
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.Source = strings.TrimSpace(filter.Source)
	return db.store.QueryEvents(ctx, studyID, filter)
}

// CompactStudy merges SSTables for a study: L0→L1 then L1→L2 when each level has ≥2 files.
