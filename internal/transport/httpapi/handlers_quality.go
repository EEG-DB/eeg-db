package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/EEG-DB/eeg-db/pkg/audit"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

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
