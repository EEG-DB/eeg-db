package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb-storage/pkg/domain"
)

const maxImportEDFUploadBytes int64 = 2 << 30 // 2 GiB

// ImportEDFResponse is returned after a successful EDF import.
// study_id is assigned by the server in the response body (not a required upload field).
// @Description Import result; study_id is always server-generated and returned in the response.
type ImportEDFResponse struct {
	StudyID             string                      `json:"study_id" example:"1792181234567892992"`
	Name                string                      `json:"name" example:"1792181234567892992"`
	Channels            []domain.ChannelDef         `json:"channels"`
	NumSamples          int64                       `json:"num_samples" example:"153600"`
	StartIndex          uint64                      `json:"start_index"`
	EndIndex            uint64                      `json:"end_index"`
	Attributes          domain.StudyAttrs           `json:"attributes"`
	SourceFileFormat    string                      `json:"source_file_format" example:"bdfplus"` // from EDFlib content, not filename
	SourceFormatWarning string                      `json:"source_format_warning,omitempty"`
	SourceFile          *SourceFileMetadataResponse `json:"source_file,omitempty"`
	ResumeJobID         string                      `json:"resume_job_id,omitempty"`
}

func toImportEDFResponse(study *domain.StudyMetadata) ImportEDFResponse {
	resp := ImportEDFResponse{
		StudyID:             study.StudyID,
		Name:                study.Name,
		Channels:            study.Channels,
		NumSamples:          study.NumSamples,
		StartIndex:          study.StartIndex,
		EndIndex:            study.EndIndex,
		Attributes:          study.Attributes,
		SourceFileFormat:    study.SourceFileFormat,
		SourceFormatWarning: study.SourceFormatWarning,
	}
	if metadata := newStudyResponse(study).SourceFile; metadata != nil {
		resp.SourceFile = metadata
	}
	return resp
}

// handleImportEDF imports an EDF file; Study ID is always server-generated.
// @Summary      Import EDF file
// @Description  Upload an EDF file. Study ID is auto-generated (snowflake) and returned in the response body. Only file is required.
// @Tags         studies
// @Accept       multipart/form-data
// @Produce      json
// @Param        file         formData  file    true   "EDF file to import"
// @Param        lab          formData  string  false  "Lab name"
// @Param        device_type  formData  string  false  "Device type"
// @Param        paradigm     formData  string  false  "Paradigm"
// @Success      201          {object}  ImportEDFResponse
// @Failure      400          {object}  map[string]string
// @Failure      409          {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/import/edf [post]
func (s *databaseScope) handleImportEDF(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportEDFUploadBytes)
	err := r.ParseMultipartForm(100 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	if form := strings.TrimSpace(r.FormValue("study_id")); form != "" {
		writeError(w, http.StatusBadRequest, "study_id must not be sent; server assigns the study ID")
		return
	}
	s.finishImportEDF(w, r)
}

// finishImportEDF saves the uploaded file and runs ImportEDF.
func (s *databaseScope) finishImportEDF(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.Header.Get("X-Resume-Job"))
	if jobID == "" {
		jobID = strings.TrimSpace(r.FormValue("resume_job_id"))
	}
	if jobID != "" {
		study, err := s.services.ImportEDFResume(r.Context(), jobID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "resume failed: "+err.Error())
			return
		}
		s.auditImportRequest(r, study, map[string]interface{}{"resume_job_id": jobID})
		writeJSON(w, http.StatusOK, toImportEDFResponse(study))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required: "+err.Error())
		return
	}
	defer file.Close()

	attrs := domain.StudyAttrs{
		Lab:        r.FormValue("lab"),
		DeviceType: r.FormValue("device_type"),
		Paradigm:   r.FormValue("paradigm"),
	}

	source := sourceFileFromRequest(r, header.Filename)
	study, err := s.services.ImportEDF(r.Context(), file, header.Filename, attrs, source)
	if err != nil {
		if partial, jobID, incomplete := application.IncompleteImportDetails(err); incomplete {
			metadata := partial.Metadata()
			resp := toImportEDFResponse(metadata)
			resp.ResumeJobID = jobID
			s.auditImportRequest(r, metadata, map[string]interface{}{
				"resume_job_id": jobID,
				"incomplete":    true,
			})
			writeJSON(w, http.StatusAccepted, resp)
			return
		}
		writeError(w, http.StatusInternalServerError, "import failed: "+err.Error())
		return
	}
	s.auditImportRequest(r, study, nil)
	writeJSON(w, http.StatusCreated, toImportEDFResponse(study))
}

func (s *databaseScope) auditImportRequest(r *http.Request, study *domain.StudyMetadata, detail map[string]interface{}) {
	if detail == nil {
		detail = make(map[string]interface{})
	}
	detail["channels"] = len(study.Channels)
	detail["samples"] = study.NumSamples
	detail["format"] = study.SourceFileFormat
	if source := study.SourceFile; source != nil {
		detail["source_uri"] = source.SourceURI
		detail["original_name"] = source.OriginalName
		detail["sha256"] = source.SHA256
		detail["size_bytes"] = source.SizeBytes
		detail["imported_by"] = source.ImportedBy
		detail["software_version"] = source.SoftwareVersion
	}
	s.auditRequest(r, audit.ActionImportEDF, study.StudyID, detail)
}

// handleExportEDF exports a study to EDF format
// @Summary      Export EDF file
// @Description  Export a study to EDF format for download
// @Tags         studies
// @Accept       json
// @Produce      octet-stream
// @Param        studyID  path      string  true  "Study ID"
// @Success      200  {file}    binary  "EDF file"
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/export [post]
func (s *databaseScope) handleExportEDF(w http.ResponseWriter, r *http.Request) {

	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	artifact, err := s.services.ExportEDF(r.Context(), studyID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer artifact.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-EEGDB-Source-File-Format", artifact.SourceFileFormat)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", artifact.Filename))
	s.auditRequest(r, audit.ActionExportEDF, studyID, map[string]interface{}{
		"format": artifact.SourceFileFormat,
		"output": artifact.Filename,
	})
	http.ServeContent(w, r, artifact.Filename, time.Time{}, artifact.Content)
}

// --- Data query handlers ---

// ChannelDataResponse represents channel query response
// @Description Response for channel data query
