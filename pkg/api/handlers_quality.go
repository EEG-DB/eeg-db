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
