package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/domain"
)

// ChannelDataResponse represents channel query response.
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
// @Param        studyID    path      string  true   "Study ID"
// @Param        channelID  path      int     true   "Channel ID"
// @Param        start      query     int     false  "Start timestamp (us since epoch)"
// @Param        end        query     int     false  "End timestamp (us since epoch)"
// @Param        idx_start  query     int     false  "Start sample index"
// @Param        idx_end    query     int     false  "End sample index"
// @Param        reference  query     string  false  "Reference channel IDs for query-time rereference, e.g. 1 or 1,2"
// @Success      200        {object}  ChannelDataResponse
// @Failure      400        {object}  map[string]string
// @Failure      404        {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/channels/{channelID}/data [get]
func (s *databaseScope) handleQueryChannel(w http.ResponseWriter, r *http.Request) {
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	// Path: /api/v1/studies/{id}/channels/{ch}/data
	studyID, channelID, ok := pathStudyAndChannel(r)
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
			study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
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
		samples, effectiveRate, err := s.services.QueryChannelDownsample(r.Context(), studyID, channelID, startIndex, endIndex, factor, method)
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
	dataType, dtErr := s.services.GetChannelDataType(r.Context(), studyID, channelID)
	if dtErr != nil {
		writeError(w, http.StatusNotFound, dtErr.Error())
		return
	}

	if dataType == domain.DataTypeADC_RAW_INT24 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []int32
		var err error
		if useIndex {
			samples, err = s.services.QueryChannelInt24ByIndex(r.Context(), studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.services.QueryChannelInt24Range(r.Context(), studyID, channelID, startTime, endTime)
		} else {
			samples, err = s.services.QueryChannelInt24(r.Context(), studyID, channelID)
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

	if dataType == domain.DataTypeFLOAT32 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []float32
		var err error
		if useIndex {
			samples, err = s.services.QueryChannelFloat32ByIndex(r.Context(), studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.services.QueryChannelFloat32Range(r.Context(), studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.services.QueryChannelFloat32ByIndex(r.Context(), studyID, channelID, study.StartIndex, end)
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

	if dataType == domain.DataTypeFLOAT64 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []float64
		var err error
		if useIndex {
			samples, err = s.services.QueryChannelFloat64ByIndex(r.Context(), studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.services.QueryChannelFloat64Range(r.Context(), studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.services.QueryChannelFloat64ByIndex(r.Context(), studyID, channelID, study.StartIndex, end)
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

	if dataType == domain.DataTypeINT64 {
		if len(referenceIDs) > 0 {
			writeError(w, http.StatusBadRequest, "reference is only supported for int16 channels")
			return
		}
		var samples []int64
		var err error
		if useIndex {
			samples, err = s.services.QueryChannelInt64ByIndex(r.Context(), studyID, channelID, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, err = s.services.QueryChannelInt64Range(r.Context(), studyID, channelID, startTime, endTime)
		} else {
			study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, err = s.services.QueryChannelInt64ByIndex(r.Context(), studyID, channelID, study.StartIndex, end)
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
			samples, unit, err = s.services.QueryChannelRereferenceByIndex(r.Context(), studyID, channelID, referenceIDs, startIndex, endIndex)
		} else if startTime != 0 || endTime != 0 {
			samples, unit, err = s.services.QueryChannelRereferenceRange(r.Context(), studyID, channelID, referenceIDs, startTime, endTime)
		} else {
			study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
			if stErr != nil {
				writeError(w, http.StatusNotFound, stErr.Error())
				return
			}
			end := study.EndIndex
			if end == 0 {
				end = ^uint64(0)
			}
			samples, unit, err = s.services.QueryChannelRereferenceByIndex(r.Context(), studyID, channelID, referenceIDs, study.StartIndex, end)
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
		samples, err = s.services.QueryChannelByIndex(r.Context(), studyID, channelID, startIndex, endIndex)
	} else if startTime != 0 || endTime != 0 {
		samples, err = s.services.QueryChannelRange(r.Context(), studyID, channelID, startTime, endTime)
	} else {
		samples, err = s.services.QueryChannel(r.Context(), studyID, channelID)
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
		study, stErr := s.services.GetStudyMetadata(r.Context(), studyID)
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
