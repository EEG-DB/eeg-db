package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/quality"
)

const maxQualityScoreRanges = 10000

// handleQueryQuality godoc
// @Summary      Query quality annotations
// @Description  Query quality annotations and summaries for a study
// @Tags         quality
// @Produce      json
// @Param        studyID   path   string  true   "Study ID"
// @Param        type      query  string  false  "Quality type"
// @Param        severity  query  string  false  "Severity"
// @Param        source    query  string  false  "Annotation source"
// @Param        channel   query  int     false  "Channel ID"
// @Param        idx_start query  int     false  "Start sample index"
// @Param        idx_end   query  int     false  "End sample index"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/quality [get]
func (s *databaseScope) handleQueryQuality(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	overview, err := s.services.QueryQualityOverview(r.Context(), filter)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionQueryQuality, studyID, map[string]interface{}{
		"count": overview.Count,
	})
	writeJSON(w, http.StatusOK, overview)
}

// handleAddQualityAnnotation godoc
// @Summary      Add a quality annotation
// @Description  Add a manual or external quality annotation to a study
// @Tags         quality
// @Accept       json
// @Produce      json
// @Param        studyID    path  string                    true  "Study ID"
// @Param        annotation body  domain.QualityAnnotation  true  "Quality annotation"
// @Success      201  {object}  domain.QualityAnnotation
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/quality [post]
func (s *databaseScope) handleAddQualityAnnotation(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	var annotation domain.QualityAnnotation
	if err := json.NewDecoder(r.Body).Decode(&annotation); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	annotation.StudyID = studyID
	stored, err := s.services.AddQualityAnnotationByOperator(r.Context(), annotation, requestOperator(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionAddQuality, studyID, map[string]interface{}{
		"id": stored.ID, "type": stored.Type, "severity": stored.Severity, "source": stored.Source,
	})
	writeJSON(w, http.StatusCreated, stored)
}

// @Summary Update a quality annotation
// @Tags quality
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param annotationID path int true "Annotation ID"
// @Param annotation body domain.QualityAnnotation true "Updated annotation"
// @Success 200 {object} domain.QualityAnnotation
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/quality/{annotationID} [patch]
func (s *databaseScope) handleUpdateQualityAnnotation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("annotationID"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid annotation ID")
		return
	}
	var annotation domain.QualityAnnotation
	if err := json.NewDecoder(r.Body).Decode(&annotation); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	annotation.ID, annotation.StudyID = id, r.PathValue("studyID")
	stored, err := s.services.UpdateQualityAnnotationByOperator(r.Context(), annotation, requestOperator(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionUpdateQuality, annotation.StudyID, map[string]interface{}{"id": id})
	writeJSON(w, http.StatusOK, stored)
}

// @Summary Delete a quality annotation
// @Tags quality
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param annotationID path int true "Annotation ID"
// @Success 200 {object} map[string]interface{}
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/quality/{annotationID} [delete]
func (s *databaseScope) handleDeleteQualityAnnotation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("annotationID"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid annotation ID")
		return
	}
	studyID := r.PathValue("studyID")
	if err := s.services.DeleteQualityAnnotation(r.Context(), studyID, id); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionDeleteQuality, studyID, map[string]interface{}{"id": id})
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "deleted", "id": id})
}

// handleQualityScan runs the built-in detector with optional JSON thresholds.
//
// Request body is decoded directly into quality.DetectorOptions, then normalized
// and validated before Database work starts. This makes the scan response reproducible:
// report.detector_options is the exact option set used by db.ScanQuality.
// @Summary      Scan study quality
// @Description  Run the built-in artifact and signal-quality detector
// @Tags         quality
// @Accept       json
// @Produce      json
// @Param        studyID path   string                   true   "Study ID"
// @Param        async   query  bool                     false  "Submit as an asynchronous job"
// @Param        options body   quality.DetectorOptions  false  "Detector thresholds"
// @Success      200  {object}  domain.QualityScanReport
// @Success      202  {object}  application.AdminJob
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/quality/scan [post]
func (s *databaseScope) handleQualityScan(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	var opts quality.DetectorOptions
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&opts); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
	}
	if r.URL.Query().Get("async") == "1" || strings.EqualFold(r.URL.Query().Get("async"), "true") {
		job := s.adminJobs.SubmitQualityScan(studyID, opts)
		s.auditRequest(r, audit.ActionScanQuality, studyID, map[string]interface{}{
			"async": true, "job_id": job.ID,
		})
		writeJSON(w, http.StatusAccepted, job)
		return
	}
	report, err := s.services.ScanQuality(r.Context(), studyID, opts)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionScanQuality, studyID, map[string]interface{}{
		"algorithm": report.Algorithm, "algorithm_version": report.AlgorithmVersion,
		"detector_options": report.DetectorOptions, "scanned_channels": report.ScannedChannels,
		"annotations": len(report.Annotations),
	})
	writeJSON(w, http.StatusOK, report)
}

// handleQualityScore godoc
// @Summary      Calculate a quality score
// @Description  Calculate one quality score for a study, channel, or index range
// @Tags         quality
// @Produce      json
// @Param        studyID   path   string  true   "Study ID"
// @Param        channel   query  int     false  "Channel ID"
// @Param        idx_start query  int     false  "Start sample index"
// @Param        idx_end   query  int     false  "End sample index"
// @Success      200  {object}  domain.QualityScore
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/quality/score [get]
func (s *databaseScope) handleQualityScore(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	score, err := s.services.QualityScore(r.Context(), filter)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionQueryQualityScore, studyID, map[string]interface{}{
		"channel_id":  filter.ChannelID,
		"idx_start":   filter.StartIndex,
		"idx_end":     filter.EndIndex,
		"score":       score.Score,
		"grade":       score.Grade,
		"annotations": score.AnnotationCount,
	})
	writeJSON(w, http.StatusOK, score)
}

// handleQualityScores returns a multi-granularity quality score view.
//
// Call chain:
//   - parse the same annotation filter used by /quality/score
//   - compute one study-level score for the requested range
//   - compute one channel-level score per requested channel
//   - optionally split the requested index range into windows and score each
//
// Query params:
//   - channels=0,1,2 limits channel/range scores; omitted means all channels
//   - idx_start / idx_end restrict every scope to an index interval
//   - range_samples enables fixed-window range scoring
//   - range_step overrides the range step; default equals range_samples
//
// @Summary      Calculate quality scores
// @Description  Return study, channel, and optional fixed-range quality scores
// @Tags         quality
// @Produce      json
// @Param        studyID      path   string  true   "Study ID"
// @Param        channels     query  string  false  "Comma-separated channel IDs"
// @Param        idx_start    query  int     false  "Start sample index"
// @Param        idx_end      query  int     false  "End sample index"
// @Param        range_samples query int     false  "Samples per score window"
// @Param        range_step   query  int     false  "Score window step"
// @Success      200  {object}  application.QualityScoresResult
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/quality/scores [get]
func (s *databaseScope) handleQualityScores(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	baseFilter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	baseFilter.ChannelID = nil
	channelIDs, err := parseQualityScoreChannelIDs(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rangeSamples, rangeStep, err := parseQualityRangeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.services.QueryQualityScores(r.Context(), application.QualityScoresQuery{
		StudyID:      studyID,
		Filter:       baseFilter,
		Channels:     channelIDs,
		RangeSamples: rangeSamples,
		RangeStep:    rangeStep,
		MaxRanges:    maxQualityScoreRanges,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.auditRequest(r, audit.ActionQueryQualityScores, studyID, map[string]interface{}{
		"channels":      channelIDs,
		"idx_start":     baseFilter.StartIndex,
		"idx_end":       baseFilter.EndIndex,
		"range_samples": rangeSamples,
		"range_step":    rangeStep,
		"range_scores":  len(result.Ranges),
	})
	writeJSON(w, http.StatusOK, result)
}

func parseQualityFilter(studyID string, r *http.Request) (domain.QueryQualityFilter, error) {
	q := r.URL.Query()
	filter := domain.QueryQualityFilter{
		StudyID:  studyID,
		Type:     strings.TrimSpace(q.Get("type")),
		Severity: strings.TrimSpace(q.Get("severity")),
		Source:   strings.TrimSpace(q.Get("source")),
	}
	if v := q.Get("channel"); v != "" {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return filter, err
		}
		ch := uint16(n)
		filter.ChannelID = &ch
	}
	if v := q.Get("idx_start"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.StartIndex = &n
	}
	if v := q.Get("idx_end"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.EndIndex = &n
	}
	if v := q.Get("start"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.StartTimeUS = &n
	}
	if v := q.Get("end"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return filter, err
		}
		filter.EndTimeUS = &n
	}
	return filter, nil
}

func parseQualityScoreChannelIDs(r *http.Request) ([]uint16, error) {
	q := r.URL.Query()
	if v := q.Get("channel"); v != "" {
		channelID, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return nil, err
		}
		cid := uint16(channelID)
		return []uint16{cid}, nil
	}
	if v := q.Get("channels"); v != "" {
		return parseChannelIDs(v)
	}
	return nil, nil
}

func parseQualityRangeParams(r *http.Request) (uint64, uint64, error) {
	q := r.URL.Query()
	rangeSamples, err := parseOptionalUint64(q.Get("range_samples"))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range_samples")
	}
	rangeStep, err := parseOptionalUint64(q.Get("range_step"))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range_step")
	}
	if rangeSamples == 0 {
		return 0, 0, nil
	}
	if rangeStep == 0 {
		rangeStep = rangeSamples
	}
	return rangeSamples, rangeStep, nil
}

func parseOptionalUint64(value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	return strconv.ParseUint(value, 10, 64)
}

func (s *databaseScope) qualityMarksForChannelQuery(w http.ResponseWriter, r *http.Request, studyID string, channelID uint16, useIndex bool, startIndex, endIndex uint64, startTime, endTime int64) ([]domain.QualityAnnotation, bool, bool) {
	q := r.URL.Query()
	includeMarks := q.Get("include_quality_marks") == "1" || strings.EqualFold(q.Get("include_quality_marks"), "true")
	filterMode := strings.TrimSpace(q.Get("quality_filter"))
	if filterMode == "" {
		filterMode = "all"
	}
	filter := domain.QueryQualityFilter{StudyID: studyID, ChannelID: &channelID}
	if useIndex {
		filter.StartIndex = &startIndex
		filter.EndIndex = &endIndex
	} else if startTime != 0 || endTime != 0 {
		if startTime != 0 {
			filter.StartTimeUS = &startTime
		}
		if endTime != 0 {
			filter.EndTimeUS = &endTime
		}
	}
	decision, err := s.services.ReviewSignalQuality(r.Context(), application.SignalQualityReview{
		Filter: filter, IncludeMarks: includeMarks, FilterMode: filterMode,
	})
	if err != nil {
		writeServiceError(w, err)
		return nil, false, false
	}
	if len(decision.Blocking) > 0 {
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"error":               fmt.Sprintf("query range overlaps %d quality annotation(s)", len(decision.Blocking)),
			"quality_filter":      decision.FilterMode,
			"quality_annotations": decision.Blocking,
		})
		return nil, true, true
	}
	return decision.Annotations, false, true
}
