package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/api/pb"
)

// WriteSampleRequest represents a single sample write request.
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
func (s *HTTPServer) handleWriteSample(w http.ResponseWriter, r *http.Request) {

	studyID, channelID, ok := pathStudyAndChannel(r)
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
func (s *HTTPServer) handleWriteBatch(w http.ResponseWriter, r *http.Request) {

	studyID := r.PathValue("studyID")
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
func (s *HTTPServer) handleFlushMemTable(w http.ResponseWriter, r *http.Request) {

	studyID := r.PathValue("studyID")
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
