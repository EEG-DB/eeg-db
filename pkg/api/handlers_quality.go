package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/quality"
)

const maxQualityScoreRanges = 10000

type qualityScoresResponse struct {
	StudyID      string                `json:"study_id"`
	Study        common.QualityScore   `json:"study"`
	Channels     []common.QualityScore `json:"channels"`
	Ranges       []common.QualityScore `json:"ranges,omitempty"`
	RangeSamples uint64                `json:"range_samples,omitempty"`
	RangeStep    uint64                `json:"range_step,omitempty"`
}

// handleQuality queries or creates quality annotations for a study.
func (s *Server) handleQuality(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleQueryQuality(w, r)
	case http.MethodPost:
		s.handleAddQualityAnnotation(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleQueryQuality(w http.ResponseWriter, r *http.Request) {
	studyID := extractStudyIDFromPath(r.URL.Path, "/quality")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	annotations, err := s.database.QueryQualityAnnotations(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	summaries, err := s.database.QualitySummaries(studyID)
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

func (s *Server) handleAddQualityAnnotation(w http.ResponseWriter, r *http.Request) {
	studyID := extractStudyIDFromPath(r.URL.Path, "/quality")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	var annotation common.QualityAnnotation
	if err := json.NewDecoder(r.Body).Decode(&annotation); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	annotation.StudyID = studyID
	if annotation.Source == "" {
		annotation.Source = common.QualitySourceManual
	}
	if annotation.ReviewedBy == "" {
		annotation.ReviewedBy = requestOperator(r)
	}
	stored, err := s.database.AddQualityAnnotation(annotation)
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
func (s *Server) handleQualityScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	studyID := extractStudyIDFromPath(r.URL.Path, "/quality/scan")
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
		writeJSON(w, http.StatusAccepted, s.submitQualityScanJob(studyID, opts))
		return
	}
	report, err := s.database.ScanQuality(studyID, opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleQualityScore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	studyID := extractStudyIDFromPath(r.URL.Path, "/quality/score")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	filter, err := parseQualityFilter(studyID, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	score, err := s.database.QualityScore(filter)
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
func (s *Server) handleQualityScores(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	studyID := extractStudyIDFromPath(r.URL.Path, "/quality/scores")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	study, err := s.database.GetStudy(studyID)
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

	studyScore, err := s.database.QualityScore(baseFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	channelScores := make([]common.QualityScore, 0, len(channelIDs))
	for _, channelID := range channelIDs {
		filter := baseFilter
		ch := channelID
		filter.ChannelID = &ch
		score, err := s.database.QualityScore(filter)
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
	rangeScores := []common.QualityScore(nil)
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

func parseQualityFilter(studyID string, r *http.Request) (common.QueryQualityFilter, error) {
	q := r.URL.Query()
	filter := common.QueryQualityFilter{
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

func parseQualityScoreChannelIDs(r *http.Request, study *common.Study) ([]uint16, error) {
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

func qualityScoreIndexBounds(study *common.Study, filter common.QueryQualityFilter) (uint64, uint64) {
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

func (s *Server) computeQualityRangeScores(base common.QueryQualityFilter, channelIDs []uint16, start, end, window, step uint64) ([]common.QualityScore, error) {
	if window == 0 || step == 0 {
		return nil, fmt.Errorf("range_samples and range_step must be > 0")
	}
	out := []common.QualityScore{}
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
			score, err := s.database.QualityScore(filter)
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

func (s *Server) qualityMarksForChannelQuery(w http.ResponseWriter, r *http.Request, studyID string, channelID uint16, useIndex bool, startIndex, endIndex uint64, startTime, endTime int64) ([]common.QualityAnnotation, bool, bool) {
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

	filter := common.QueryQualityFilter{StudyID: studyID, ChannelID: &channelID}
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
	annotations, err := s.database.QueryQualityAnnotations(filter)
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

func blockingQualityAnnotations(annotations []common.QualityAnnotation, mode string) []common.QualityAnnotation {
	var out []common.QualityAnnotation
	for _, annotation := range annotations {
		switch mode {
		case "clean":
			if annotation.Severity != common.QualitySeverityInfo {
				out = append(out, annotation)
			}
		case "exclude_bad":
			if annotation.Severity == common.QualitySeverityBad || annotation.Severity == common.QualitySeverityUnusable {
				out = append(out, annotation)
			}
		case "exclude_unusable":
			if annotation.Severity == common.QualitySeverityUnusable {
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
