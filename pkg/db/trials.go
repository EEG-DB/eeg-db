package db

import (
	"sort"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
)

// QueryTrials returns computed trials grouped by event trial_id.
func (db *DB) QueryTrials(studyID string, filter common.QueryTrialsFilter) ([]common.Trial, error) {
	if _, err := db.store.Get(studyID); err != nil {
		return nil, err
	}
	events, err := db.QueryEvents(studyID, common.QueryEventsFilter{
		StartUS: filter.StartUS,
		EndUS:   filter.EndUS,
		TrialID: strings.TrimSpace(filter.TrialID),
	})
	if err != nil {
		return nil, err
	}
	trials := buildTrials(events)
	out := make([]common.Trial, 0, len(trials))
	for _, trial := range trials {
		if !trialMatchesFilter(trial, filter) {
			continue
		}
		out = append(out, trial)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartUS == out[j].StartUS {
			return out[i].TrialID < out[j].TrialID
		}
		return out[i].StartUS < out[j].StartUS
	})
	return out, nil
}

func buildTrials(events []common.Event) []common.Trial {
	byID := map[string][]common.Event{}
	for _, event := range events {
		if event.TrialID == "" {
			continue
		}
		byID[event.TrialID] = append(byID[event.TrialID], event)
	}
	trials := make([]common.Trial, 0, len(byID))
	for trialID, trialEvents := range byID {
		sort.Slice(trialEvents, func(i, j int) bool {
			return trialEvents[i].Onset < trialEvents[j].Onset
		})
		trial := common.Trial{
			TrialID:    trialID,
			StartUS:    trialEvents[0].Onset,
			EndUS:      trialEvents[0].EndUS(),
			Events:     append([]common.Event(nil), trialEvents...),
			Attributes: map[string]string{},
		}
		for _, event := range trialEvents {
			if event.Onset < trial.StartUS {
				trial.StartUS = event.Onset
			}
			if end := event.EndUS(); end > trial.EndUS {
				trial.EndUS = end
			}
			switch event.Type {
			case common.EventTypeStimulus:
				if trial.Stimulus == nil {
					e := event
					trial.Stimulus = &e
					if condition := firstNonEmpty(event.Attributes["condition"], event.Attributes["trial_type"], event.Code); condition != "" {
						trial.Condition = condition
					}
				}
			case common.EventTypeResponse:
				if trial.Response == nil {
					e := event
					trial.Response = &e
					if correct, ok := parseBoolAttr(event.Attributes["correct"]); ok {
						trial.Correct = &correct
					}
				}
			case common.EventTypeArtifact:
				trial.Artifacts = append(trial.Artifacts, event)
			case common.EventTypeMarker:
				trial.Markers = append(trial.Markers, event)
			}
			for key, value := range event.Attributes {
				if strings.HasPrefix(key, "trial_") && trial.Attributes[key] == "" {
					trial.Attributes[key] = value
				}
			}
		}
		if trial.Stimulus != nil && trial.Response != nil && trial.Response.Onset >= trial.Stimulus.Onset {
			rt := trial.Response.Onset - trial.Stimulus.Onset
			trial.ReactionTimeUS = &rt
		}
		if len(trial.Attributes) == 0 {
			trial.Attributes = nil
		}
		trials = append(trials, trial)
	}
	return trials
}

func trialMatchesFilter(trial common.Trial, filter common.QueryTrialsFilter) bool {
	if filter.StimulusCode != "" && (trial.Stimulus == nil || trial.Stimulus.Code != filter.StimulusCode) {
		return false
	}
	if filter.ResponseCode != "" && (trial.Response == nil || trial.Response.Code != filter.ResponseCode) {
		return false
	}
	if filter.Condition != "" && trial.Condition != filter.Condition {
		return false
	}
	if filter.Correct != nil {
		if trial.Correct == nil || *trial.Correct != *filter.Correct {
			return false
		}
	}
	if filter.HasArtifact != nil {
		hasArtifact := len(trial.Artifacts) > 0
		if hasArtifact != *filter.HasArtifact {
			return false
		}
	}
	return true
}

func parseBoolAttr(value string) (bool, bool) {
	if value == "" {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "y", "correct":
		return true, true
	case "0", "false", "no", "n", "incorrect":
		return false, true
	default:
		parsed, err := strconv.ParseBool(value)
		return parsed, err == nil
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
