package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/domain"
)

// handleQueryERP godoc
// @Summary      Query ERP aggregates
// @Description  Aggregate event-locked epochs into mean, standard deviation, and SEM
// @Tags         analysis
// @Produce      json
// @Param        studyID           path   string  true   "Study ID"
// @Param        pre_ms            query  int     true   "Milliseconds before each event"
// @Param        post_ms           query  int     true   "Milliseconds after each event"
// @Param        channels          query  string  false  "Comma-separated channel IDs"
// @Param        type              query  string  false  "Event type"
// @Param        code              query  string  false  "Event code prefix"
// @Param        trial_id          query  string  false  "Trial ID"
// @Param        source            query  string  false  "Event source"
// @Param        physical          query  bool    false  "Return physical values"
// @Param        reference         query  string  false  "Comma-separated reference channel IDs"
// @Param        reject_artifact   query  bool    false  "Reject epochs overlapping artifacts"
// @Param        baseline_start_ms query  int     false  "Baseline start relative to event"
// @Param        baseline_end_ms   query  int     false  "Baseline end relative to event"
// @Success      200  {object}  application.ERPResult
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/erp [get]
func (s *databaseScope) handleQueryERP(w http.ResponseWriter, r *http.Request) {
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
	study, err := s.services.GetStudyMetadata(r.Context(), studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	q := r.URL.Query()
	preMS, err := parseRequiredInt64(q.Get("pre_ms"), "pre_ms")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	postMS, err := parseRequiredInt64(q.Get("post_ms"), "post_ms")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if preMS < 0 || postMS <= 0 {
		writeError(w, http.StatusBadRequest, "pre_ms must be >= 0 and post_ms must be > 0")
		return
	}
	channelIDs, err := parseEpochChannelIDs(q.Get("channels"), study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid reference param: "+err.Error())
		return
	}
	rejectArtifact := q.Get("reject_artifact") == "1" || strings.EqualFold(q.Get("reject_artifact"), "true")
	baselineStart, baselineEnd, err := parseBaselineMS(q.Get("baseline_start_ms"), q.Get("baseline_end_ms"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	filter := domain.QueryEventsFilter{
		Type:       firstNonEmpty(q.Get("type"), q.Get("event_type")),
		CodePrefix: q.Get("code"),
		TrialID:    q.Get("trial_id"),
		Source:     q.Get("source"),
	}
	result, err := s.services.QueryERP(r.Context(), application.ERPQuery{
		Study: study, StudyID: studyID, Filter: filter, PreMS: preMS, PostMS: postMS,
		Channels: channelIDs, Physical: physical, References: referenceIDs,
		RejectArtifacts: rejectArtifact, BaselineStartMS: baselineStart, BaselineEndMS: baselineEnd,
		MaxSamples: s.maxQuerySamples,
	})
	if err != nil {
		var limitErr *application.QueryLimitError
		var validationErr *application.AnalysisValidationError
		switch {
		case errors.As(err, &limitErr):
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		case errors.As(err, &validationErr):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.auditRequest(r, audit.ActionQueryERP, studyID, map[string]interface{}{
		"count":          result.Count,
		"rejected_count": result.RejectedCount,
		"channels":       channelIDs,
		"pre_ms":         preMS,
		"post_ms":        postMS,
		"physical":       physical,
		"references":     referenceIDs,
		"event_type":     filter.Type,
		"event_code":     filter.CodePrefix,
	})
	writeJSON(w, http.StatusOK, result)
}

func parseBaselineMS(startValue, endValue string) (*int64, *int64, error) {
	if startValue == "" && endValue == "" {
		return nil, nil, nil
	}
	if startValue == "" || endValue == "" {
		return nil, nil, fmt.Errorf("baseline_start_ms and baseline_end_ms must be provided together")
	}
	start, err := strconv.ParseInt(startValue, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid baseline_start_ms")
	}
	end, err := strconv.ParseInt(endValue, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid baseline_end_ms")
	}
	if end <= start {
		return nil, nil, fmt.Errorf("baseline_end_ms must be > baseline_start_ms")
	}
	return &start, &end, nil
}
