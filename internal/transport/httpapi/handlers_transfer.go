package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/ingest"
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
	SSTablePath         string                      `json:"sstable_path,omitempty"`
	Attributes          domain.StudyAttrs           `json:"attributes"`
	SourceFileFormat    string                      `json:"source_file_format" example:"bdfplus"` // from EDFlib content, not filename
	SourceFormatWarning string                      `json:"source_format_warning,omitempty"`
	SourceFile          *SourceFileMetadataResponse `json:"source_file,omitempty"`
	ResumeJobID         string                      `json:"resume_job_id,omitempty"`
}

func toImportEDFResponse(study *domain.Study) ImportEDFResponse {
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
	if len(study.SSTableFiles) > 0 {
		resp.SSTablePath = study.SSTableFiles[0].FilePath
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
	if err := r.ParseMultipartForm(100 << 20); err != nil {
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
		writeJSON(w, http.StatusOK, toImportEDFResponse(study))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required: "+err.Error())
		return
	}
	defer file.Close()

	tmpDir := filepath.Join(s.services.DataDir(), "tmp")
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "create tmp dir: "+err.Error())
		return
	}
	// Use Base to strip any directory components and prevent path traversal.
	tmpPath := filepath.Join(tmpDir, filepath.Base(header.Filename))

	out, err := os.Create(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "save file: "+err.Error())
		return
	}
	if _, err := io.Copy(out, file); err != nil {
		out.Close()
		writeError(w, http.StatusInternalServerError, "save file: "+err.Error())
		return
	}
	out.Close()

	attrs := domain.StudyAttrs{
		Lab:        r.FormValue("lab"),
		DeviceType: r.FormValue("device_type"),
		Paradigm:   r.FormValue("paradigm"),
	}

	source := sourceFileFromRequest(r, header.Filename, tmpPath)
	study, err := s.services.ImportEDFWithSource(r.Context(), tmpPath, attrs, source)
	if err != nil {
		var inc *ingest.IncompleteError
		if errors.As(err, &inc) {
			resp := toImportEDFResponse(inc.Study)
			resp.ResumeJobID = inc.JobID
			writeJSON(w, http.StatusAccepted, resp)
			return
		}
		writeError(w, http.StatusInternalServerError, "import failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toImportEDFResponse(study))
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

	study, err := s.services.GetStudy(r.Context(), studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	tmpDir := filepath.Join(s.services.DataDir(), "tmp")
	_ = os.MkdirAll(tmpDir, 0755)

	source, err := ingest.RequireSourceFileType(study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ext := ingest.ExportFileExtension(source)
	outputPath := filepath.Join(tmpDir, studyID+ext)

	exporter := ingest.NewEDFExporter()
	result, err := exporter.Export(study, outputPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "export failed: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-EEGDB-Source-File-Format", result.SourceFileFormat)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s%s\"", studyID, ext))
	s.auditRequest(r, "export_edf", studyID, map[string]interface{}{
		"format": result.SourceFileFormat,
		"output": filepath.Base(outputPath),
	})
	http.ServeFile(w, r, outputPath)
}

// --- Data query handlers ---

// ChannelDataResponse represents channel query response
// @Description Response for channel data query
