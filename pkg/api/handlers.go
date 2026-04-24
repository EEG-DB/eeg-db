package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/ingest"
)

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

func (s *Server) handleCreateStudy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		StudyID    string              `json:"study_id"`
		Name       string              `json:"name"`
		Attributes common.StudyAttrs   `json:"attributes"`
		Channels   []common.ChannelDef `json:"channels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if req.StudyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	study := &common.Study{
		StudyID:    req.StudyID,
		Name:       req.Name,
		Attributes: req.Attributes,
		Channels:   req.Channels,
		CreatedAt:  time.Now().UTC(),
	}

	if err := s.database.CreateStudy(study); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, study)
}

func (s *Server) handleListStudies(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	ids := s.database.ListStudies()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_ids": ids,
		"count":     len(ids),
	})
}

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

	writeJSON(w, http.StatusOK, study)
}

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

	if err := s.database.DeleteStudy(studyID); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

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

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"studies": results,
		"count":   len(results),
	})
}

// --- Import / Export handlers ---

func (s *Server) handleImportEDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Extract study ID from path: /api/v1/studies/{id}/import
	studyID := extractStudyIDFromPath(r.URL.Path, "/import")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	// Parse multipart form
	if err := r.ParseMultipartForm(100 << 20); err != nil { // 100MB max
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required: "+err.Error())
		return
	}
	defer file.Close()

	// Save uploaded file temporarily
	tmpDir := filepath.Join(s.database.DataDir(), "tmp")
	_ = osMkdirAll(tmpDir, 0755)
	tmpPath := filepath.Join(tmpDir, header.Filename)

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

	// Parse attributes from form
	attrs := common.StudyAttrs{
		Lab:        r.FormValue("lab"),
		DeviceType: r.FormValue("device_type"),
		Paradigm:   r.FormValue("paradigm"),
	}

	study, err := s.database.ImportEDF(tmpPath, studyID, attrs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "import failed: "+err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, study)
}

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
	outputPath := filepath.Join(tmpDir, studyID+".edf")

	exporter := ingest.NewEDFExporter()
	_, err = exporter.Export(study, outputPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "export failed: "+err.Error())
		return
	}

	// Serve file for download
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.edf\"", studyID))
	http.ServeFile(w, r, outputPath)
}

// --- Data query handlers ---

func (s *Server) handleQueryChannel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Path: /api/v1/studies/{id}/channels/{ch}/data
	studyID, channelID, ok := extractStudyAndChannel(r.URL.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Parse time range
	query := r.URL.Query()
	var startTime, endTime int64
	if startStr := query.Get("start"); startStr != "" {
		startTime, _ = strconv.ParseInt(startStr, 10, 64)
	}
	if endStr := query.Get("end"); endStr != "" {
		endTime, _ = strconv.ParseInt(endStr, 10, 64)
	}

	var samples []int16
	var err error
	if startTime != 0 || endTime != 0 {
		samples, err = s.database.QueryChannelRange(studyID, channelID, startTime, endTime)
	} else {
		samples, err = s.database.QueryChannel(studyID, channelID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id":     studyID,
		"channel_id":   channelID,
		"sample_count": len(samples),
		"samples":      samples,
	})
}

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

	var req struct {
		Timestamp int64 `json:"timestamp"`
		Value     int16 `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	if req.Timestamp == 0 {
		req.Timestamp = time.Now().UnixMicro()
	}

	if err := s.database.WriteSample(studyID, channelID, req.Timestamp, req.Value); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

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

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	stats := s.database.Stats()
	writeJSON(w, http.StatusOK, stats)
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
