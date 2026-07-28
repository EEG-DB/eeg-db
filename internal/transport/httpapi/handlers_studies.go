package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
)

// CreateStudyRequest represents the request body for creating a study.
// @Description Request body for creating a new study
type CreateStudyRequest struct {
	Name       string                     `json:"name" example:"Baseline Recording"`
	Attributes domain.StudyAttrs          `json:"attributes"`
	Channels   []domain.ChannelDef        `json:"channels"`
	SourceFile *domain.SourceFileMetadata `json:"source_file,omitempty"`
}

// handleCreateStudy creates a new study
// @Summary      Create a new study
// @Description  Create a new EEG study with channels and attributes. study_id is assigned by the server in the response; do not send study_id in the request body.
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        request  body      CreateStudyRequest  true  "Study creation request"
// @Success      201      {object}  domain.Study
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies [post]
func (s *databaseScope) handleCreateStudy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StudyID *string `json:"study_id"`
		CreateStudyRequest
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if req.StudyID != nil && strings.TrimSpace(*req.StudyID) != "" {
		writeError(w, http.StatusBadRequest, "study_id must not be sent; server assigns the study ID")
		return
	}

	study := &domain.Study{
		Name:       req.CreateStudyRequest.Name,
		Attributes: req.CreateStudyRequest.Attributes,
		Channels:   req.CreateStudyRequest.Channels,
		SourceFile: req.CreateStudyRequest.SourceFile,
		CreatedAt:  time.Now().UTC(),
	}
	if study.SourceFile != nil {
		if study.SourceFile.ImportedBy == "" {
			study.SourceFile.ImportedBy = requestOperator(r)
		}
		if study.SourceFile.SoftwareVersion == "" {
			study.SourceFile.SoftwareVersion = domain.EEGDBVersion
		}
		if study.SourceFile.ImportedAt.IsZero() {
			study.SourceFile.ImportedAt = time.Now().UTC()
		}
	}

	if err := s.services.CreateStudy(r.Context(), study); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, study)
}

// handleListStudies returns a list of all study IDs
// @Summary      List all studies
// @Description  Get a list of all study IDs in the database
// @Tags         studies
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "{\"study_ids\":[],\"count\":0}"
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies [get]
func (s *databaseScope) handleListStudies(w http.ResponseWriter, r *http.Request) {
	ids := s.services.ListStudies(r.Context())
	s.auditRequest(r, "list_studies", "", map[string]interface{}{
		"count": len(ids),
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_ids": ids,
		"count":     len(ids),
	})
}

// handleGetStudy returns a single study by ID
// @Summary      Get a study
// @Description  Get detailed information about a specific study
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        studyID  path      string  true  "Study ID"
// @Success      200  {object}  domain.Study
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID} [get]
func (s *databaseScope) handleGetStudy(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	study, err := s.services.GetStudy(r.Context(), studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	s.auditRequest(r, "get_study", studyID, nil)
	writeJSON(w, http.StatusOK, study)
}

// UpdateStudyRequest represents the request body for updating a study
// @Description Request body for updating a study
type UpdateStudyRequest struct {
	Name       string              `json:"name" example:"Updated Name"`
	Attributes domain.StudyAttrs   `json:"attributes"`
	Channels   []domain.ChannelDef `json:"channels"`
}

// handleUpdateStudy updates a study's metadata
// @Summary      Update a study
// @Description  Update study name, attributes, or channels
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        studyID  path      string             true  "Study ID"
// @Param        request  body      UpdateStudyRequest  true  "Study update request"
// @Success      200      {object}  domain.Study
// @Failure      400      {object}  map[string]string
// @Failure      404      {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID} [put]
func (s *databaseScope) handleUpdateStudy(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	var req struct {
		Name       string              `json:"name"`
		Attributes domain.StudyAttrs   `json:"attributes"`
		Channels   []domain.ChannelDef `json:"channels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	study, err := s.services.GetStudy(r.Context(), studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	if req.Name != "" {
		study.Name = req.Name
	}
	if req.Attributes.Lab != "" || len(req.Attributes.Custom) > 0 {
		study.Attributes = req.Attributes
	}
	if len(req.Channels) > 0 {
		study.Channels = req.Channels
	}

	if err := s.services.UpdateStudy(r.Context(), study); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, study)
}

// handleDeleteStudy deletes a study
// @Summary      Delete a study
// @Description  Delete a study and all its associated data
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        studyID  path      string  true  "Study ID"
// @Success      200  {object}  map[string]string  "{\"status\":\"deleted\"}"
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID} [delete]
func (s *databaseScope) handleDeleteStudy(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	if err := s.services.DeleteStudyWithAuditDetail(r.Context(), studyID, requestAuditDetail(r)); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// handleSearchStudies searches studies by attributes
// @Summary      Search studies
// @Description  Search studies by attributes (lab, paradigm, device_type, etc.)
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        lab          query     string  false  "Lab name"
// @Param        paradigm     query     string  false  "Paradigm"
// @Param        device_type  query     string  false  "Device type"
// @Param        population   query     string  false  "Population"
// @Param        condition    query     string  false  "Condition"
// @Param        session      query     string  false  "Session"
// @Success      200  {object}  map[string]interface{}  "{\"studies\":[],\"count\":0}"
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/search [get]
func (s *databaseScope) handleSearchStudies(w http.ResponseWriter, r *http.Request) {
	// Parse query parameters as attribute filters
	attrs := make(map[string]string)
	for key, values := range r.URL.Query() {
		if len(values) > 0 && values[0] != "" {
			attrs[key] = values[0]
		}
	}

	if len(attrs) == 0 {
		writeError(w, http.StatusBadRequest, "at least one search attribute is required")
		return
	}

	results, err := s.services.FindStudies(r.Context(), attrs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.auditRequest(r, "search_studies", "", map[string]interface{}{
		"attrs": attrs,
		"count": len(results),
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"studies": results,
		"count":   len(results),
	})
}

// --- Import / Export handlers ---

// ImportEDFResponse is returned after a successful EDF import.
// study_id is assigned by the server in the response body (not a required upload field).
// @Description Import result; study_id is always server-generated and returned in the response.
