package db

import (
	"fmt"
	"sort"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
)

func (db *DB) AppendEvents(studyID string, events []common.Event) error {
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
	if err != nil {
		return err
	}
	study.Events = append(study.Events, events...)
	sort.Slice(study.Events, func(i, j int) bool {
		return study.Events[i].Onset < study.Events[j].Onset
	})
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// ReplaceEventsBySource replaces events for a study that match an exact source.
func (db *DB) ReplaceEventsBySource(studyID, source string, events []common.Event) error {
	if source == "" {
		return fmt.Errorf("source is required")
	}
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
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
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// ReplaceEventsBySourceAlgorithm replaces automatic events matching source,
// algorithm, and algorithm_version attributes.
func (db *DB) ReplaceEventsBySourceAlgorithm(studyID, source, algorithm, version string, events []common.Event) error {
	if source == "" || algorithm == "" || version == "" {
		return fmt.Errorf("source, algorithm, and version are required")
	}
	study, err := db.store.Get(studyID)
	if err != nil {
		return err
	}
	events, err = common.ValidateEvents(events)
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
	if err := db.store.Update(study); err != nil {
		return err
	}
	return db.eventIndex.ReplaceStudyEvents(studyID, study.Events)
}

// QueryEvents returns study events matching filter.
func (db *DB) QueryEvents(studyID string, filter common.QueryEventsFilter) ([]common.Event, error) {
	if _, err := db.store.Get(studyID); err != nil {
		return nil, err
	}
	filter.Type = strings.ToLower(strings.TrimSpace(filter.Type))
	filter.TrialID = strings.TrimSpace(filter.TrialID)
	filter.Source = strings.TrimSpace(filter.Source)
	return db.eventIndex.Query(studyID, filter)
}

// CompactStudy merges SSTables for a study: L0→L1 then L1→L2 when each level has ≥2 files.
