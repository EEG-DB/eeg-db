package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/quality"
)

const maxQualityScoreRanges = 10000

type qualityScoresResponse struct {
	StudyID      string                `json:"study_id"`
	Study        domain.QualityScore   `json:"study"`
	Channels     []domain.QualityScore `json:"channels"`
	Ranges       []domain.QualityScore `json:"ranges,omitempty"`
	RangeSamples uint64                `json:"range_samples,omitempty"`
	RangeStep    uint64                `json:"range_step,omitempty"`
}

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
// @Router       /api/v1/studies/{studyID}/quality [get]
func (s *HTTPServer) handleQueryQuality(w http.ResponseWriter, r *http.Request) {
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
	annotations, err := s.services.QueryQualityAnnotations(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	summaries, err := s.services.QualitySummaries(studyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, "query_quality", studyID, map[string]interface{}{
		"count": len(annotations),
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id":    studyID,
		"count":       len(annotations),
		"annotations": annotations,
		"summaries":   summaries,
	})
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
// @Router       /api/v1/studies/{studyID}/quality [post]
func (s *HTTPServer) handleAddQualityAnnotation(w http.ResponseWriter, r *http.Request) {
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
	if annotation.Source == "" {
		annotation.Source = domain.QualitySourceManual
	}
	if annotation.ReviewedBy == "" {
		annotation.ReviewedBy = requestOperator(r)
	}
	stored, err := s.services.AddQualityAnnotation(annotation)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, stored)
}

// handleQualityScan runs the built-in detector with optional JSON thresholds.
//
// Request body is decoded directly into quality.DetectorOptions, then normalized
// and validated before DB work starts. This makes the scan response reproducible:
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
// @Router       /api/v1/studies/{studyID}/quality/scan [post]
func (s *HTTPServer) handleQualityScan(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	opts := quality.DefaultDetectorOptions()
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&opts); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
	}
	opts = opts.Normalize()
	if err := opts.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.URL.Query().Get("async") == "1" || strings.EqualFold(r.URL.Query().Get("async"), "true") {
		writeJSON(w, http.StatusAccepted, s.adminJobs.SubmitQualityScan(studyID, opts))
		return
	}
	report, err := s.services.ScanQualityContext(r.Context(), studyID, opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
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
// @Router       /api/v1/studies/{studyID}/quality/score [get]
func (s *HTTPServer) handleQualityScore(w http.ResponseWriter, r *http.Request) {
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
	score, err := s.services.QualityScore(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, "query_quality_score", studyID, map[string]interface{}{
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
// @Success      200  {object}  qualityScoresResponse
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{studyID}/quality/scores [get]
func (s *HTTPServer) handleQualityScores(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	study, err := s.services.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	baseFilter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	baseFilter.ChannelID = nil
	channelIDs, err := parseQualityScoreChannelIDs(r, study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	studyScore, err := s.services.QualityScore(baseFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	channelScores := make([]domain.QualityScore, 0, len(channelIDs))
	for _, channelID := range channelIDs {
		filter := baseFilter
		ch := channelID
		filter.ChannelID = &ch
		score, err := s.services.QualityScore(filter)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		channelScores = append(channelScores, score)
	}

	rangeSamples, rangeStep, err := parseQualityRangeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rangeScores := []domain.QualityScore(nil)
	if rangeSamples > 0 {
		start, end := qualityScoreIndexBounds(study, baseFilter)
		if end <= start {
			writeError(w, http.StatusBadRequest, "quality score range is empty")
			return
		}
		rangeScores, err = s.computeQualityRangeScores(baseFilter, channelIDs, start, end, rangeSamples, rangeStep)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	s.auditRequest(r, "query_quality_scores", studyID, map[string]interface{}{
		"channels":      channelIDs,
		"idx_start":     baseFilter.StartIndex,
		"idx_end":       baseFilter.EndIndex,
		"range_samples": rangeSamples,
		"range_step":    rangeStep,
		"range_scores":  len(rangeScores),
	})
	writeJSON(w, http.StatusOK, qualityScoresResponse{
		StudyID:      studyID,
		Study:        studyScore,
		Channels:     channelScores,
		Ranges:       rangeScores,
		RangeSamples: rangeSamples,
		RangeStep:    rangeStep,
	})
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

func parseQualityScoreChannelIDs(r *http.Request, study *domain.Study) ([]uint16, error) {
	q := r.URL.Query()
	if v := q.Get("channel"); v != "" {
		channelID, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return nil, err
		}
		cid := uint16(channelID)
		if _, ok := findChannel(study, cid); !ok {
			return nil, fmt.Errorf("channel %d not found", cid)
		}
		return []uint16{cid}, nil
	}
	if v := q.Get("channels"); v != "" {
		return parseEpochChannelIDs(v, study)
	}
	out := make([]uint16, 0, len(study.Channels))
	for _, channel := range study.Channels {
		out = append(out, channel.ChannelID)
	}
	return out, nil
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

func qualityScoreIndexBounds(study *domain.Study, filter domain.QueryQualityFilter) (uint64, uint64) {
	start := study.StartIndex
	end := study.EndIndex
	if end <= start && study.NumSamples > 0 {
		end = uint64(study.NumSamples)
	}
	if filter.StartIndex != nil {
		start = *filter.StartIndex
	}
	if filter.EndIndex != nil {
		end = *filter.EndIndex
	}
	return start, end
}

func (s *HTTPServer) computeQualityRangeScores(base domain.QueryQualityFilter, channelIDs []uint16, start, end, window, step uint64) ([]domain.QualityScore, error) {
	if window == 0 || step == 0 {
		return nil, fmt.Errorf("range_samples and range_step must be > 0")
	}
	out := []domain.QualityScore{}
	for rangeStart := start; rangeStart < end; rangeStart += step {
		rangeEnd := rangeStart + window
		if rangeEnd > end {
			rangeEnd = end
		}
		for _, channelID := range channelIDs {
			if len(out) >= maxQualityScoreRanges {
				return nil, fmt.Errorf("too many quality range scores; narrow the range or increase range_step")
			}
			filter := base
			ch := channelID
			filter.ChannelID = &ch
			filter.StartIndex = &rangeStart
			filter.EndIndex = &rangeEnd
			score, err := s.services.QualityScore(filter)
			if err != nil {
				return nil, err
			}
			out = append(out, score)
		}
		if rangeEnd == end {
			break
		}
	}
	return out, nil
}

func (s *HTTPServer) qualityMarksForChannelQuery(w http.ResponseWriter, r *http.Request, studyID string, channelID uint16, useIndex bool, startIndex, endIndex uint64, startTime, endTime int64) ([]domain.QualityAnnotation, bool, bool) {
	q := r.URL.Query()
	includeMarks := q.Get("include_quality_marks") == "1" || strings.EqualFold(q.Get("include_quality_marks"), "true")
	filterMode := strings.TrimSpace(q.Get("quality_filter"))
	if filterMode == "" {
		filterMode = "all"
	}
	if !validQualityFilterMode(filterMode) {
		writeError(w, http.StatusBadRequest, "quality_filter must be one of: all, clean, exclude_bad, exclude_unusable")
		return nil, false, false
	}
	if filterMode == "all" && !includeMarks {
		return nil, false, true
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
	annotations, err := s.services.QueryQualityAnnotations(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false, false
	}
	blocking := blockingQualityAnnotations(annotations, filterMode)
	if len(blocking) > 0 {
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"error":               fmt.Sprintf("query range overlaps %d quality annotation(s)", len(blocking)),
			"quality_filter":      filterMode,
			"quality_annotations": blocking,
		})
		return nil, true, true
	}
	if includeMarks {
		return annotations, false, true
	}
	return nil, false, true
}

func blockingQualityAnnotations(annotations []domain.QualityAnnotation, mode string) []domain.QualityAnnotation {
	var out []domain.QualityAnnotation
	for _, annotation := range annotations {
		switch mode {
		case "clean":
			if annotation.Severity != domain.QualitySeverityInfo {
				out = append(out, annotation)
			}
		case "exclude_bad":
			if annotation.Severity == domain.QualitySeverityBad || annotation.Severity == domain.QualitySeverityUnusable {
				out = append(out, annotation)
			}
		case "exclude_unusable":
			if annotation.Severity == domain.QualitySeverityUnusable {
				out = append(out, annotation)
			}
		case "all", "":
		}
	}
	return out
}

func validQualityFilterMode(mode string) bool {
	switch mode {
	case "all", "clean", "exclude_bad", "exclude_unusable":
		return true
	default:
		return false
	}
}
