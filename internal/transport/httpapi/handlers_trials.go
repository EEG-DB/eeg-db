package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb-storage/pkg/domain"
)

// handleQueryTrials godoc
// @Summary      Query trials
// @Description  Group study events by trial ID and filter the resulting trials
// @Tags         analysis
// @Produce      json
// @Param        studyID       path   string  true   "Study ID"
// @Param        trial_id      query  string  false  "Trial ID"
// @Param        stimulus_code query  string  false  "Stimulus code"
// @Param        response_code query  string  false  "Response code"
// @Param        condition     query  string  false  "Trial condition"
// @Param        start         query  int     false  "Start timestamp in microseconds"
// @Param        end           query  int     false  "End timestamp in microseconds"
// @Param        correct       query  bool    false  "Correct response filter"
// @Param        has_artifact  query  bool    false  "Artifact presence filter"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/trials [get]
func (s *databaseScope) handleQueryTrials(w http.ResponseWriter, r *http.Request) {
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseTrialFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	trials, err := s.services.QueryTrials(r.Context(), studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, audit.ActionQueryTrials, studyID, map[string]interface{}{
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

func parseTrialFilter(r *http.Request) (domain.QueryTrialsFilter, error) {
	q := r.URL.Query()
	filter := domain.QueryTrialsFilter{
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
