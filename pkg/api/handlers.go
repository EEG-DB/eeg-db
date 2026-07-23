package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/api/pb"
	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/ingest"
)

const maxImportEDFUploadBytes int64 = 2 << 30 // 2 GiB

// response helpers

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// --- Study handlers ---

// CreateStudyRequest represents the request body for creating a study
// @Description Request body for creating a new study
type CreateStudyRequest struct {
	Name       string                     `json:"name" example:"Baseline Recording"`
	Attributes common.StudyAttrs          `json:"attributes"`
	Channels   []common.ChannelDef        `json:"channels"`
	SourceFile *common.SourceFileMetadata `json:"source_file,omitempty"`
}

// handleCreateStudy creates a new study
// @Summary      Create a new study
// @Description  Create a new EEG study with channels and attributes. study_id is assigned by the server in the response; do not send study_id in the request body.
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        request  body      CreateStudyRequest  true  "Study creation request"
// @Success      201      {object}  common.Study
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  map[string]string
// @Router       /api/v1/studies [post]
func (s *Server) handleCreateStudy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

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

	study := &common.Study{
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
			study.SourceFile.SoftwareVersion = common.EEGDBVersion
		}
		if study.SourceFile.ImportedAt.IsZero() {
			study.SourceFile.ImportedAt = time.Now().UTC()
		}
	}

	if err := s.database.CreateStudy(study); err != nil {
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
// @Router       /api/v1/studies [get]
func (s *Server) handleListStudies(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	ids := s.database.ListStudies()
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
// @Param        id   path      string  true  "Study ID"
// @Success      200  {object}  common.Study
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{id} [get]
func (s *Server) handleGetStudy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := strings.TrimPrefix(r.URL.Path, "/api/v1/studies/")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	study, err := s.database.GetStudy(studyID)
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
	Attributes common.StudyAttrs   `json:"attributes"`
	Channels   []common.ChannelDef `json:"channels"`
}

// handleUpdateStudy updates a study's metadata
// @Summary      Update a study
// @Description  Update study name, attributes, or channels
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        id       path      string             true  "Study ID"
// @Param        request  body      UpdateStudyRequest  true  "Study update request"
// @Success      200      {object}  common.Study
// @Failure      400      {object}  map[string]string
// @Failure      404      {object}  map[string]string
// @Router       /api/v1/studies/{id} [put]
func (s *Server) handleUpdateStudy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := strings.TrimPrefix(r.URL.Path, "/api/v1/studies/")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	var req struct {
		Name       string              `json:"name"`
		Attributes common.StudyAttrs   `json:"attributes"`
		Channels   []common.ChannelDef `json:"channels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	study, err := s.database.GetStudy(studyID)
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

	if err := s.database.UpdateStudy(study); err != nil {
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
// @Param        id   path      string  true  "Study ID"
// @Success      200  {object}  map[string]string  "{\"status\":\"deleted\"}"
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{id} [delete]
func (s *Server) handleDeleteStudy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := strings.TrimPrefix(r.URL.Path, "/api/v1/studies/")
	studyID = strings.Split(studyID, "/")[0]
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	if err := s.database.DeleteStudyWithAuditDetail(studyID, requestAuditDetail(r)); err != nil {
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
// @Router       /api/v1/studies/search [get]
func (s *Server) handleSearchStudies(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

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

	results, err := s.database.FindStudies(attrs)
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
type ImportEDFResponse struct {
	StudyID             string                     `json:"study_id" example:"1792181234567892992"`
	Name                string                     `json:"name" example:"1792181234567892992"`
	Channels            []common.ChannelDef        `json:"channels"`
	NumSamples          int64                      `json:"num_samples" example:"153600"`
	StartIndex          uint64                     `json:"start_index"`
	EndIndex            uint64                     `json:"end_index"`
	SSTablePath         string                     `json:"sstable_path,omitempty"`
	Attributes          common.StudyAttrs          `json:"attributes"`
	SourceFileFormat    string                     `json:"source_file_format" example:"bdfplus"` // from EDFlib content, not filename
	SourceFormatWarning string                     `json:"source_format_warning,omitempty"`
	SourceFile          *common.SourceFileMetadata `json:"source_file,omitempty"`
	ResumeJobID         string                     `json:"resume_job_id,omitempty"`
}

func toImportEDFResponse(study *common.Study) ImportEDFResponse {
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
		SourceFile:          study.SourceFile,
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
// @Router       /api/v1/import/edf [post]
func (s *Server) handleImportEDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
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
func (s *Server) finishImportEDF(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.Header.Get("X-Resume-Job"))
	if jobID == "" {
		jobID = strings.TrimSpace(r.FormValue("resume_job_id"))
	}
	if jobID != "" {
		study, err := s.database.ImportEDFResume(jobID)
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

	tmpDir := filepath.Join(s.database.DataDir(), "tmp")
	if err := osMkdirAll(tmpDir, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "create tmp dir: "+err.Error())
		return
	}
	// Use Base to strip any directory components and prevent path traversal.
	tmpPath := filepath.Join(tmpDir, filepath.Base(header.Filename))

	out, err := osCreate(tmpPath)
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

	attrs := common.StudyAttrs{
		Lab:        r.FormValue("lab"),
		DeviceType: r.FormValue("device_type"),
		Paradigm:   r.FormValue("paradigm"),
	}

	source := sourceFileFromRequest(r, header.Filename, tmpPath)
	study, err := s.database.ImportEDFWithSource(tmpPath, attrs, source)
	if err != nil {
		var inc *db.ImportIncompleteError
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
// @Param        id   path      string  true  "Study ID"
// @Success      200  {file}    binary  "EDF file"
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{id}/export [post]
func (s *Server) handleExportEDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := extractStudyIDFromPath(r.URL.Path, "/export")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	study, err := s.database.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	tmpDir := filepath.Join(s.database.DataDir(), "tmp")
	_ = osMkdirAll(tmpDir, 0755)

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
type ChannelDataResponse struct {
	StudyID     string  `json:"study_id" example:"study_001"`
	ChannelID   uint16  `json:"channel_id" example:"0"`
	SampleCount int     `json:"sample_count" example:"512"`
	Samples     []int16 `json:"samples"`
}

// handleQueryChannel queries channel data by time or index range
// @Summary      Query channel data
// @Description  Query EEG channel data by sample index range or timestamp range
// @Tags         channels
// @Accept       json
// @Produce      json
// @Param        id         path      string  true   "Study ID"
// @Param        ch         path      int     true   "Channel ID"
// @Param        start      query     int     false  "Start timestamp (us since epoch)"
// @Param        end        query     int     false  "End timestamp (us since epoch)"
// @Param        idx_start  query     int     false  "Start sample index"
// @Param        idx_end    query     int     false  "End sample index"
// @Param        reference  query     string  false  "Reference channel IDs for query-time rereference, e.g. 1 or 1,2"
// @Success      200        {object}  ChannelDataResponse
// @Failure      400        {object}  map[string]string
// @Failure      404        {object}  map[string]string
// @Router       /api/v1/studies/{id}/channels/{ch}/data [get]
func (s *Server) handleQueryChannel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	// Path: /api/v1/studies/{id}/channels/{ch}/data
	studyID, channelID, ok := extractStudyAndChannel(r.URL.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Parse query parameters: support both time (us) and index-based queries
	query := r.URL.Query()
	var startTime, endTime int64
	var startIndex, endIndex uint64
	var useIndex bool

	if startStr := query.Get("start"); startStr != "" {
		var parseErr error
		startTime, parseErr = strconv.ParseInt(startStr, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid start param: "+parseErr.Error())
			return
		}
	}
	if endStr := query.Get("end"); endStr != "" {
		var parseErr error
		endTime, parseErr = strconv.ParseInt(endStr, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid end param: "+parseErr.Error())
			return
		}
	}
	if idxStartStr := query.Get("idx_start"); idxStartStr != "" {
		var parseErr error
		startIndex, parseErr = strconv.ParseUint(idxStartStr, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid idx_start param: "+parseErr.Error())
			return
		}
		useIndex = true
	}
	if idxEndStr := query.Get("idx_end"); idxEndStr != "" {
		var parseErr error
		endIndex, parseErr = strconv.ParseUint(idxEndStr, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid idx_end param: "+parseErr.Error())
			return
		}
		useIndex = true
	}
	if useIndex && s.rejectIndexWindowTooLarge(w, startIndex, endIndex, 1) {
		return
	}
	referenceIDs, refErr := parseReferenceQuery(query)
	if refErr != nil {
		writeError(w, http.StatusBadRequest, "invalid reference param: "+refErr.Error())
		return
	}

	// Downsample query (int16 channels only).
	if dsStr := query.Get("downsample"); dsStr != "" {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference cannot be combined with downsample")
			return
		}
		factor, parseErr := strconv.Atoi(dsStr)
		if parseErr != nil || factor < 1 {
			writeError(w, http.StatusBadRequest, "invalid downsample param")
			return
		}
		method := query.Get("method")
		if method == "" {
			method = "mean"
		}
		if !useIndex {
			study, stErr := s.database.GetStudy(studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			startIndex = study.StartIndex
			endIndex = study.EndIndex
			if endIndex == 0 {
				endIndex = ^uint64(0)
			}
		}
		samples, effectiveRate, err := s.database.QueryChannelDownsample(studyID, channelID, startIndex, endIndex, factor, method)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":        channelID,
			"idx_start":         startIndex,
			"idx_end":           endIndex,
			"sample_count":      len(samples),
			"data_type":         "int16",
			"downsample_factor": factor,
			"method":            method,
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":              studyID,
			"channel_id":            channelID,
			"sample_count":          len(samples),
			"data_type":             "int16",
			"samples":               samples,
			"downsample_factor":     factor,
			"effective_sample_rate": effectiveRate,
		})
		return
	}

	// Detect the channel's native data type and route accordingly.
	dataType, dtErr := s.database.GetChannelDataType(studyID, channelID)
	if dtErr != nil {
		writeError(w, http.StatusNotFound, dtErr.Error())
		return
	}

	if dataType == common.DataTypeADC_RAW_INT24 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []int32
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelInt24ByIndex(studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.database.QueryChannelInt24Range(studyID, channelID, startTime, endTime)
		} else {
			samples, err = s.database.QueryChannelInt24(studyID, channelID)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "int24",
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":     studyID,
			"channel_id":   channelID,
			"sample_count": len(samples),
			"data_type":    "int24",
			"samples":      samples,
		})
		return
	}

	if dataType == common.DataTypeFLOAT32 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []float32
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelFloat32ByIndex(studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.database.QueryChannelFloat32Range(studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.database.GetStudy(studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelFloat32ByIndex(studyID, channelID, study.StartIndex, end)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "float32",
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":     studyID,
			"channel_id":   channelID,
			"sample_count": len(samples),
			"data_type":    "float32",
			"samples":      samples,
		})
		return
	}

	if dataType == common.DataTypeFLOAT64 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []float64
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelFloat64ByIndex(studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.database.QueryChannelFloat64Range(studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.database.GetStudy(studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelFloat64ByIndex(studyID, channelID, study.StartIndex, end)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "float64",
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":     studyID,
			"channel_id":   channelID,
			"sample_count": len(samples),
			"data_type":    "float64",
			"samples":      samples,
		})
		return
	}

	if dataType == common.DataTypeINT64 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []int64
		var err error
		if useIndex {
			samples, err = s.database.QueryChannelInt64ByIndex(studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.database.QueryChannelInt64Range(studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.database.GetStudy(studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.database.QueryChannelInt64ByIndex(studyID, channelID, study.StartIndex, end)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "int64",
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":     studyID,
			"channel_id":   channelID,
			"sample_count": len(samples),
			"data_type":    "int64",
			"samples":      samples,
		})
		return
	}

	if len(referenceIDs) > 0 {
		var samples []float64
		var unit string
		var err error
		if useIndex {
			samples, unit, err = s.database.QueryChannelRereferenceByIndex(studyID, channelID, referenceIDs, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, unit, err = s.database.QueryChannelRereferenceRange(studyID, channelID, referenceIDs, startTime, endTime)
		} else {
			study, stErr := s.database.GetStudy(studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, unit, err = s.database.QueryChannelRereferenceByIndex(studyID, channelID, referenceIDs, study.StartIndex, end)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.rejectIfQueryTooLarge(w, len(samples)) {
			return
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "rereferenced",
			"references":   referenceIDs,
		})
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"study_id":     studyID,
			"channel_id":   channelID,
			"sample_count": len(samples),
			"data_type":    "rereferenced",
			"unit":         unit,
			"references":   referenceIDs,
			"samples":      samples,
		})
		return
	}

	var samples []int16
	var err error
	if useIndex {
		samples, err = s.database.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
	} else if startTime != 0 || endTime != 0 {
		samples, err = s.database.QueryChannelRange(studyID, channelID, startTime, endTime)
	} else {
		samples, err = s.database.QueryChannel(studyID, channelID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.rejectIfQueryTooLarge(w, len(samples)) {
		return
	}

	qualityMarks, qualityBlocked, qualityOK := s.qualityMarksForChannelQuery(w, r, studyID, channelID, useIndex, startIndex, endIndex, startTime, endTime)
	if !qualityOK || qualityBlocked {
		return
	}

	physical := query.Get("physical") == "1" || strings.EqualFold(query.Get("physical"), "true")
	if physical {
		study, stErr := s.database.GetStudy(studyID)
		if stErr != nil {
			writeError(w, http.StatusNotFound, stErr.Error())
			return
		}
		resp := physicalResponse(study, channelID, samples)
		resp["study_id"] = studyID
		resp["channel_id"] = channelID
		if qualityMarks != nil {
			resp["quality_annotations"] = qualityMarks
		}
		s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
			"channel_id":   channelID,
			"idx_start":    startIndex,
			"idx_end":      endIndex,
			"sample_count": len(samples),
			"data_type":    "physical",
		})
		writeJSON(w, http.StatusOK, resp)
		return
	}

	s.auditRequest(r, "query_channel", studyID, map[string]interface{}{
		"channel_id":   channelID,
		"idx_start":    startIndex,
		"idx_end":      endIndex,
		"sample_count": len(samples),
		"data_type":    "int16",
	})
	resp := map[string]interface{}{
		"study_id":     studyID,
		"channel_id":   channelID,
		"sample_count": len(samples),
		"data_type":    "int16",
		"samples":      samples,
	}
	if qualityMarks != nil {
		resp["quality_annotations"] = qualityMarks
	}
	writeJSON(w, http.StatusOK, resp)
}

// WriteSampleRequest represents a single sample write request
// @Description Request body for writing a single sample
type WriteSampleRequest struct {
	SampleIndex uint64 `json:"sample_index" example:"0"`
	Value       int16  `json:"value" example:"100"`
}

// handleWriteSample writes a single sample to a channel
// @Summary      Write single sample
// @Description  Write a single EEG sample to a specific channel
// @Tags         channels
// @Accept       json
// @Produce      json
// @Param        id       path      string              true  "Study ID"
// @Param        ch       path      int                 true  "Channel ID"
// @Param        request  body      WriteSampleRequest  true  "Sample data"
// @Success      200      {object}  map[string]string   "{\"status\":\"ok\"}"
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/studies/{id}/channels/{ch}/data [post]
func (s *Server) handleWriteSample(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID, channelID, ok := extractStudyAndChannel(r.URL.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	contentType := r.Header.Get("Content-Type")
	isProtobuf := strings.Contains(contentType, "application/x-protobuf") || strings.Contains(contentType, "application/protobuf")

	var sampleIndex uint64
	var value int16

	if isProtobuf {
		// Protobuf binary encoding
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body: "+err.Error())
			return
		}
		req, err := pb.UnmarshalWriteSampleRequest(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "decode protobuf: "+err.Error())
			return
		}
		sampleIndex = uint64(req.GetSampleIndex())
		value = int16(req.GetValue())
	} else {
		// JSON encoding (default)
		var req struct {
			SampleIndex uint64 `json:"sample_index"`
			Value       int16  `json:"value"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		sampleIndex = req.SampleIndex
		value = req.Value
	}

	if err := s.database.WriteSample(studyID, channelID, sampleIndex, value); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if isProtobuf {
		resp := &pb.WriteSampleResponse{Status: "ok"}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
		w.Write(pb.MarshalWriteSampleResponse(resp))
	} else {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// WriteBatchRequest represents a batch write request
// @Description Request body for batch writing samples
type WriteBatchRequest struct {
	StartIndex uint64  `json:"start_index" example:"0"`
	Values     []int16 `json:"values"`
}

// WriteBatchResponse represents a batch write response
// @Description Response for batch write
type WriteBatchResponse struct {
	Status  string `json:"status" example:"ok"`
	Written int    `json:"written" example:"512"`
}

// handleWriteBatch handles batch sample writes (high-throughput protobuf endpoint).
// JSON mode accepts only continuous batches: start_index + values.
// @Summary      Write batch samples
// @Description  Write multiple samples to a channel in batch (supports JSON and Protobuf)
// @Tags         channels
// @Accept       json
// @Produce      json
// @Param        id       path      string             true  "Study ID"
// @Param        channel  query     int                true  "Channel ID"
// @Param        request  body      WriteBatchRequest  true  "Batch sample data"
// @Success      200      {object}  WriteBatchResponse
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/studies/{id}/batch [post]
func (s *Server) handleWriteBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := extractStudyIDFromPath(r.URL.Path, "/batch")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	// Parse channel_id from query parameter
	channelIDStr := r.URL.Query().Get("channel")
	if channelIDStr == "" {
		writeError(w, http.StatusBadRequest, "channel query parameter is required")
		return
	}
	chID, err := strconv.ParseUint(channelIDStr, 10, 16)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel_id: "+err.Error())
		return
	}
	channelID := uint16(chID)

	contentType := r.Header.Get("Content-Type")
	isProtobuf := strings.Contains(contentType, "application/x-protobuf") || strings.Contains(contentType, "application/protobuf")

	var written int

	if isProtobuf {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body: "+err.Error())
			return
		}
		req, err := pb.UnmarshalWriteBatchRequest(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "decode protobuf: "+err.Error())
			return
		}

		startIdx := req.GetStartIndex()

		// Route to appropriate data type
		switch req.GetDataType() {
		case pb.DataTypeADC_RAW_INT16:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startIdx, req.GetDataType(), req.GetInt16Data())
		case pb.DataTypeADC_RAW_INT24:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startIdx, req.GetDataType(), req.GetInt24Data())
		case pb.DataTypeFLOAT32:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startIdx, req.GetDataType(), req.GetFloatData())
		case pb.DataTypeFLOAT64:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startIdx, req.GetDataType(), req.GetDoubleData())
		case pb.DataTypeINT64:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startIdx, req.GetDataType(), req.GetInt64Data())
		default:
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported data type: %d", req.GetDataType()))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		// JSON continuous mode only.
		var req struct {
			StartIndex uint64  `json:"start_index"`
			Values     []int16 `json:"values"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		startIdx := req.StartIndex
		sampleIndices := make([]uint64, len(req.Values))
		for i := range req.Values {
			sampleIndices[i] = startIdx + uint64(i)
		}
		written, err = s.database.WriteSampleBatch(studyID, channelID, sampleIndices, req.Values)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if isProtobuf {
		resp := &pb.WriteBatchResponse{Status: "ok", Written: int32(written)}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
		w.Write(pb.MarshalWriteBatchResponse(resp))
	} else {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":  "ok",
			"written": written,
		})
	}
}

// handleFlushMemTable flushes the memtable to SSTable
// @Summary      Flush memtable
// @Description  Force flush the in-memory data to persistent SSTable storage
// @Tags         studies
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "Study ID"
// @Success      200  {object}  map[string]string  "{\"status\":\"flushed\"}"
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /api/v1/studies/{id}/flush [post]
func (s *Server) handleFlushMemTable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	studyID := extractStudyIDFromPath(r.URL.Path, "/flush")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	if err := s.database.FlushMemTable(studyID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "flushed"})
}

// --- Stats handler ---

// handleStats returns database statistics
// @Summary      Get database stats
// @Description  Get database and memtable statistics
// @Tags         system
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Router       /api/v1/stats [get]
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	stats := s.database.Stats()
	memtableStats := s.database.MemTableStats()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"db":       stats,
		"memtable": memtableStats,
	})
}

// --- Helper functions ---

func extractStudyIDFromPath(path, suffix string) string {
	prefix := "/api/v1/studies/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	rest = strings.TrimSuffix(rest, suffix)
	parts := strings.Split(rest, "/")
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

func extractStudyAndChannel(path string) (string, uint16, bool) {
	// /api/v1/studies/{id}/channels/{ch}/data
	prefix := "/api/v1/studies/"
	if !strings.HasPrefix(path, prefix) {
		return "", 0, false
	}
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) < 4 {
		return "", 0, false
	}
	studyID := parts[0]
	if parts[1] != "channels" {
		return "", 0, false
	}
	chID, err := strconv.ParseUint(parts[2], 10, 16)
	if err != nil {
		return "", 0, false
	}
	return studyID, uint16(chID), true
}
