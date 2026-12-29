package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/audit"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// CreateStudyRequest represents the request body for creating a study.
// @Description Request body for creating a new study
type CreateStudyRequest struct {
	Modalities      []string                   `json:"modalities,omitempty"`
	FirstSample     int64                      `json:"first_sample,omitempty"`
	MeasurementTime string                     `json:"measurement_time,omitempty"`
	Geometry        *domain.Geometry           `json:"geometry,omitempty"`
	Name            string                     `json:"name" example:"Baseline Recording"`
	Attributes      domain.StudyAttrs          `json:"attributes"`
	Channels        []domain.ChannelDef        `json:"channels"`
	SourceFile      *SourceFileMetadataRequest `json:"source_file,omitempty"`
}

type SourceFileMetadataRequest struct {
	OriginalName string `json:"original_name,omitempty"`
	SourceURI    string `json:"source_uri,omitempty"`
	Format       string `json:"format,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
}

// StudyResponse is the public Study representation. Physical storage
// references, event collections, and server-local source paths are exposed
// only through their dedicated APIs.
type StudyResponse struct {
	Modalities          []string                    `json:"modalities,omitempty"`
	FirstSample         int64                       `json:"first_sample,omitempty"`
	MeasurementTime     string                      `json:"measurement_time,omitempty"`
	Geometry            *domain.Geometry            `json:"geometry,omitempty"`
	StudyID             string                      `json:"study_id"`
	Name                string                      `json:"name"`
	CreatedAt           time.Time                   `json:"created_at"`
	Attributes          domain.StudyAttrs           `json:"attributes"`
	StartIndex          uint64                      `json:"start_index"`
	EndIndex            uint64                      `json:"end_index"`
	NumSamples          int64                       `json:"num_samples"`
	SubjectID           string                      `json:"subject_id"`
	PatientID           string                      `json:"patient_id"`
	Channels            []domain.ChannelDef         `json:"channels"`
	DataRecordDurSec    float64                     `json:"data_record_dur_sec,omitempty"`
	RecordStartTime     time.Time                   `json:"record_start_time,omitempty"`
	SourceFileFormat    string                      `json:"source_file_format,omitempty"`
	SourceFormatWarning string                      `json:"source_format_warning,omitempty"`
	SourceFile          *SourceFileMetadataResponse `json:"source_file,omitempty"`
}

type SourceFileMetadataResponse struct {
	OriginalName    string    `json:"original_name,omitempty"`
	SourceURI       string    `json:"source_uri,omitempty"`
	Format          string    `json:"format,omitempty"`
	SHA256          string    `json:"sha256,omitempty"`
	SizeBytes       int64     `json:"size_bytes,omitempty"`
	ModifiedAt      time.Time `json:"modified_at,omitempty"`
	ImportedAt      time.Time `json:"imported_at,omitempty"`
	ImportedBy      string    `json:"imported_by,omitempty"`
	SoftwareVersion string    `json:"software_version,omitempty"`
}

func newStudyResponse(study *domain.StudyMetadata) StudyResponse {
	response := StudyResponse{
		Modalities: study.Modalities, FirstSample: study.FirstSample, MeasurementTime: study.MeasurementTime, Geometry: study.Geometry,
		StudyID:             study.StudyID,
		Name:                study.Name,
		CreatedAt:           study.CreatedAt,
		Attributes:          study.Attributes,
		StartIndex:          study.StartIndex,
		EndIndex:            study.EndIndex,
		NumSamples:          study.NumSamples,
		SubjectID:           study.SubjectID,
		PatientID:           study.PatientID,
		Channels:            study.Channels,
		DataRecordDurSec:    study.DataRecordDurSec,
		RecordStartTime:     study.RecordStartTime,
		SourceFileFormat:    study.SourceFileFormat,
		SourceFormatWarning: study.SourceFormatWarning,
	}
	if study.SourceFile != nil {
		response.SourceFile = &SourceFileMetadataResponse{
			OriginalName:    study.SourceFile.OriginalName,
			SourceURI:       study.SourceFile.SourceURI,
			Format:          study.SourceFile.Format,
			SHA256:          study.SourceFile.SHA256,
			SizeBytes:       study.SourceFile.SizeBytes,
			ModifiedAt:      study.SourceFile.ModifiedAt,
			ImportedAt:      study.SourceFile.ImportedAt,
			ImportedBy:      study.SourceFile.ImportedBy,
			SoftwareVersion: study.SourceFile.SoftwareVersion,
		}
	}
	return response
}

// handleCreateStudy creates a new study
// @Summary      Create a new study
// @Description  Create a new EEG study with channels and attributes. study_id is assigned by the server in the response; do not send study_id in the request body.
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        request  body      CreateStudyRequest  true  "Study creation request"
// @Success      201      {object}  StudyResponse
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

	study := &domain.StudyMetadata{
		Modalities: req.Modalities, FirstSample: req.FirstSample, MeasurementTime: req.MeasurementTime, Geometry: req.Geometry,
		Name:       req.CreateStudyRequest.Name,
		Attributes: req.CreateStudyRequest.Attributes,
		Channels:   req.CreateStudyRequest.Channels,
		CreatedAt:  time.Now().UTC(),
	}
	if source := req.CreateStudyRequest.SourceFile; source != nil {
		study.SourceFile = &domain.SourceFileProvenance{
			OriginalName: source.OriginalName,
			SourceURI:    source.SourceURI,
			Format:       source.Format,
			SHA256:       source.SHA256,
			SizeBytes:    source.SizeBytes,
		}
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

	study, err := s.services.CreateStudyMetadata(r.Context(), study)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionCreateStudy, study.StudyID, map[string]interface{}{
		"channel_count": len(study.Channels),
	})

	writeJSON(w, http.StatusCreated, newStudyResponse(study))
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
	ids, err := s.services.ListStudies(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionListStudies, "", map[string]interface{}{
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
// @Success      200  {object}  StudyResponse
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

	study, err := s.services.GetStudyMetadata(r.Context(), studyID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	s.auditRequest(r, audit.ActionGetStudy, studyID, nil)
	writeJSON(w, http.StatusOK, newStudyResponse(study))
}

// UpdateStudyRequest represents the request body for updating a study
// @Description Request body for updating a study
type UpdateStudyRequest struct {
	Name       *string              `json:"name,omitempty" example:"Updated Name"`
	Attributes *domain.StudyAttrs   `json:"attributes,omitempty"`
	Channels   *[]domain.ChannelDef `json:"channels,omitempty"`
}

// handleUpdateStudy updates a study's metadata
// @Summary      Update a study
// @Description  Update study name, attributes, or channels
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        studyID  path      string             true  "Study ID"
// @Param        request  body      UpdateStudyRequest  true  "Study update request"
// @Success      200      {object}  StudyResponse
// @Failure      400      {object}  map[string]string
// @Failure      404      {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID} [patch]
func (s *databaseScope) handleUpdateStudy(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	var req UpdateStudyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if req.Channels != nil {
		writeError(w, http.StatusBadRequest, "channel definitions are immutable after study creation")
		return
	}

	study, err := s.services.UpdateStudyMetadata(r.Context(), studyID, domain.StudyMetadataUpdate{
		Name: req.Name, Attributes: req.Attributes,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionUpdateStudy, studyID, map[string]interface{}{
		"name_changed":       req.Name != nil,
		"attributes_changed": req.Attributes != nil,
	})

	writeJSON(w, http.StatusOK, newStudyResponse(study))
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

	if err := s.services.DeleteStudy(r.Context(), studyID); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionDeleteStudy, studyID, nil)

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

	results, err := s.services.FindStudyMetadata(r.Context(), attrs)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	s.auditRequest(r, audit.ActionSearchStudies, "", map[string]interface{}{
		"attrs": attrs,
		"count": len(results),
	})
	responses := make([]StudyResponse, 0, len(results))
	for _, study := range results {
		responses = append(responses, newStudyResponse(study))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"studies": responses,
		"count":   len(results),
	})
}
