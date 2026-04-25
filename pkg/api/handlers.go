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

	"github.com/eegdb/eegdb/pkg/api/pb"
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

	contentType := r.Header.Get("Content-Type")
	isProtobuf := strings.Contains(contentType, "application/x-protobuf") || strings.Contains(contentType, "application/protobuf")

	var timestamp int64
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
		timestamp = req.GetTimestamp()
		value = int16(req.GetValue())
	} else {
		// JSON encoding (default)
		var req struct {
			Timestamp int64 `json:"timestamp"`
			Value     int16 `json:"value"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		timestamp = req.Timestamp
		value = req.Value
	}

	if timestamp == 0 {
		timestamp = time.Now().UnixMicro()
	}

	if err := s.database.WriteSample(studyID, channelID, timestamp, value); err != nil {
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

// handleWriteBatch handles batch sample writes (high-throughput protobuf endpoint)
// For continuous EEG data, only start_timestamp is needed. Timestamps are computed
// from the channel's sample rate: timestamp[i] = start_timestamp + i * (1e6 / sample_rate)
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

	// Get study to determine sample rate for timestamp computation
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, "study not found: "+err.Error())
		return
	}

	// Find channel sample rate
	var sampleRate float64
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			sampleRate = ch.SampleRate
			break
		}
	}
	if sampleRate <= 0 {
		sampleRate = 512 // Default fallback
	}
	intervalUs := int64(1e6 / sampleRate)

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

		startTs := req.GetStartTimestamp()
		if startTs == 0 {
			startTs = time.Now().UnixMicro()
		}

		// Route to appropriate data type
		switch req.GetDataType() {
		case pb.DataTypeADC_RAW_INT16:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startTs, intervalUs, req.GetDataType(), req.GetInt16Data())
		case pb.DataTypeADC_RAW_INT24:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startTs, intervalUs, req.GetDataType(), req.GetInt24Data())
		case pb.DataTypeFLOAT32:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startTs, intervalUs, req.GetDataType(), req.GetFloatData())
		case pb.DataTypeFLOAT64:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startTs, intervalUs, req.GetDataType(), req.GetDoubleData())
		case pb.DataTypeINT64:
			written, err = s.database.WriteContinuousBatch(studyID, channelID, startTs, intervalUs, req.GetDataType(), req.GetInt64Data())
		default:
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported data type: %d", req.GetDataType()))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		// JSON: support both old explicit timestamp mode and new continuous mode
		var req struct {
			StartTimestamp int64   `json:"start_timestamp"`
			Timestamps     []int64 `json:"timestamps"` // Optional: explicit timestamps (legacy)
			Values         []int16 `json:"values"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}

		if len(req.Timestamps) > 0 {
			// Legacy mode: explicit timestamps
			if len(req.Timestamps) != len(req.Values) {
				writeError(w, http.StatusBadRequest, "timestamps and values length mismatch")
				return
			}
			written, err = s.database.WriteSampleBatch(studyID, channelID, req.Timestamps, req.Values)
		} else {
			// Continuous mode: compute timestamps from start_timestamp
			startTs := req.StartTimestamp
			if startTs == 0 {
				startTs = time.Now().UnixMicro()
			}
			timestamps := make([]int64, len(req.Values))
			for i := range req.Values {
				timestamps[i] = startTs + int64(i)*intervalUs
			}
			written, err = s.database.WriteSampleBatch(studyID, channelID, timestamps, req.Values)
		}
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
