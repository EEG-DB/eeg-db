package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
)

func (s *Server) handleQueryTrials(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID := extractStudyIDFromPath(r.URL.Path, "/trials")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseTrialFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	trials, err := s.database.QueryTrials(studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, "query_trials", studyID, map[string]interface{}{
		"count":         len(trials),
		"trial_id":      filter.TrialID,
		"stimulus_code": filter.StimulusCode,
		"response_code": filter.ResponseCode,
		"condition":     filter.Condition,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id": studyID,
		"count":    len(trials),
		"trials":   trials,
	})
}

func parseTrialFilter(r *http.Request) (common.QueryTrialsFilter, error) {
	q := r.URL.Query()
	filter := common.QueryTrialsFilter{
		TrialID:      strings.TrimSpace(q.Get("trial_id")),
		StimulusCode: strings.TrimSpace(firstNonEmpty(q.Get("stimulus_code"), q.Get("stimulus"))),
		ResponseCode: strings.TrimSpace(firstNonEmpty(q.Get("response_code"), q.Get("response"))),
		Condition:    strings.TrimSpace(q.Get("condition")),
	}
	if v := q.Get("start"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.StartUS = n
	}
	if v := q.Get("end"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.EndUS = n
	}
	if v := q.Get("correct"); v != "" {
		n, err := strconv.ParseBool(v)
		if err != nil {
			return filter, err
		}
		filter.Correct = &n
	}
	if v := q.Get("has_artifact"); v != "" {
		n, err := strconv.ParseBool(v)
		if err != nil {
			return filter, err
		}
		filter.HasArtifact = &n
	}
	return filter, nil
}
