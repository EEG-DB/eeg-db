package db

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
)

func (s *Events) AppendEvents(ctx context.Context, studyID string, events []domain.Event) error {
	db := s.database
	if err := ctx.Err(); err != nil {
		return err
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		return err
	}
	events, err = domain.ValidateEvents(events)
	if err != nil {
		return err
	}
	study.Events = append(study.Events, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(ctx, study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(ctx, studyID, study.Events)
}

// ReplaceEventsBySource replaces events for a study that match an exact source.
func (s *Events) ReplaceEventsBySource(ctx context.Context, studyID, source string, events []domain.Event) error {
	db := s.database
	if source == "" {
		return fmt.Errorf("source is required")
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		return err
	}
	events, err = domain.ValidateEvents(events)
	if err != nil {
		return err
	}
	kept := study.Events[:0]
	for _, event := range study.Events {
		if event.Source != source {
			kept = append(kept, event)
		}
	}
	study.Events = append(kept, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(ctx, study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(ctx, studyID, study.Events)
}

// ReplaceEventsBySourceAlgorithm replaces automatic events matching source,
// algorithm, and algorithm_version attributes.
func (s *Events) ReplaceEventsBySourceAlgorithm(ctx context.Context, studyID, source, algorithm, version string, events []domain.Event) error {
	db := s.database
	if source == "" || algorithm == "" || version == "" {
		return fmt.Errorf("source, algorithm, and version are required")
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		return err
	}
	events, err = domain.ValidateEvents(events)
	if err != nil {
		return err
	}
	kept := study.Events[:0]
	for _, event := range study.Events {
		if event.Source == source && event.Attributes["algorithm"] == algorithm && event.Attributes["algorithm_version"] == version {
			continue
		}
		kept = append(kept, event)
	}
	study.Events = append(kept, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(ctx, study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(ctx, studyID, study.Events)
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
	return db.eventIndex.Query(ctx, studyID, filter)
}

// CompactStudy merges SSTables for a study: L0→L1 then L1→L2 when each level has ≥2 files.
