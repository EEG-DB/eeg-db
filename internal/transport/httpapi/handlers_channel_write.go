package httpapi

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"google.golang.org/protobuf/proto"
)

const maxSampleWriteBodyBytes = int64(64 << 20)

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
// @Param        studyID    path      string              true  "Study ID"
// @Param        channelID  path      int                 true  "Channel ID"
// @Param        request  body      WriteSampleRequest  true  "Sample data"
// @Success      200      {object}  map[string]string   "{\"status\":\"ok\"}"
// @Failure      400      {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/channels/{channelID}/data [post]
func (s *databaseScope) handleWriteSample(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSampleWriteBodyBytes)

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
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body: "+err.Error())
			return
		}
		req := new(protocolv1.WriteSampleRequest)
		err = proto.Unmarshal(body, req)
		if err != nil {
			writeError(w, http.StatusBadRequest, "decode protobuf: "+err.Error())
			return
		}
		if req.GetValue() < math.MinInt16 || req.GetValue() > math.MaxInt16 {
			writeError(w, http.StatusBadRequest, "value must fit int16")
			return
		}
		sampleIndex = req.GetSampleIndex()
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

	if err := s.services.WriteSample(r.Context(), studyID, channelID, sampleIndex, value); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionWriteSamples, studyID, map[string]interface{}{
		"channel_id": channelID, "start_index": sampleIndex, "count": 1, "data_type": "int16",
	})

	if isProtobuf {
		response, err := proto.Marshal(&protocolv1.WriteSampleResponse{Written: 1})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "encode protobuf: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/protobuf")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(response)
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
// @Param        studyID  path      string             true  "Study ID"
// @Param        channel  query     int                true  "Channel ID"
// @Param        request  body      WriteBatchRequest  true  "Batch sample data"
// @Success      200      {object}  WriteBatchResponse
// @Failure      400      {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/batch [post]
func (s *databaseScope) handleWriteBatch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSampleWriteBodyBytes)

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
		req := new(protocolv1.WriteBatchRequest)
		err = proto.Unmarshal(body, req)
		if err != nil {
			writeError(w, http.StatusBadRequest, "decode protobuf: "+err.Error())
			return
		}
		dataType, samples, err := decodeHTTPProtobufSamples(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		batch, err := domain.NewSampleBatch(dataType, samples)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		written, err = s.services.WriteContinuousBatch(r.Context(), studyID, channelID, req.GetStartIndex(), batch)
		if err != nil {
			writeServiceError(w, err)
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
		written, err = s.services.WriteSampleBatch(r.Context(), studyID, channelID, sampleIndices, req.Values)
		if err != nil {
			writeServiceError(w, err)
			return
		}
	}
	s.auditRequest(r, audit.ActionWriteSamples, studyID, map[string]interface{}{
		"channel_id": channelID, "count": written,
	})

	if isProtobuf {
		response, err := proto.Marshal(&protocolv1.WriteBatchResponse{Written: uint32(written)})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "encode protobuf: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/protobuf")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(response)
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
// @Param        studyID  path      string  true  "Study ID"
// @Success      200  {object}  map[string]string  "{\"status\":\"flushed\"}"
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/flush [post]
func (s *databaseScope) handleFlushMemTable(w http.ResponseWriter, r *http.Request) {

	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	if err := s.services.FlushMemTable(r.Context(), studyID); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionFlushStudy, studyID, nil)

	writeJSON(w, http.StatusOK, map[string]string{"status": "flushed"})
}
