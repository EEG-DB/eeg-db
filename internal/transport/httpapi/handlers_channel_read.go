package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/audit"
)

// ChannelDataResponse represents channel query response.
type ChannelDataResponse struct {
	StudyID     string  `json:"study_id"`
	ChannelID   uint16  `json:"channel_id"`
	SampleCount int     `json:"sample_count"`
	Samples     []int16 `json:"samples"`
}

// handleQueryChannel parses HTTP query syntax and delegates all signal
// selection and transformation rules to the application service.
// @Summary      Query channel data
// @Description  Read one channel by sample index or timestamp with optional conversion, reference, downsampling, and quality marks
// @Tags         channels
// @Produce      json
// @Param        databaseID  path   string  true   "Database ID"
// @Param        studyID     path   string  true   "Study ID"
// @Param        channelID   path   int     true   "Channel ID"
// @Success      200  {object}  application.SignalQueryResult
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/channels/{channelID}/data [get]
func (s *databaseScope) handleQueryChannel(w http.ResponseWriter, r *http.Request) {
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID, channelID, ok := pathStudyAndChannel(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	request, err := signalQueryFromRequest(r, studyID, channelID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	qualityRequested := q.Get("quality_filter") != "" || q.Get("include_quality_marks") == "1" || strings.EqualFold(q.Get("include_quality_marks"), "true")
	if qualityRequested && (request.Downsample != 0 || len(request.References) > 0) {
		writeError(w, http.StatusBadRequest, "quality filtering and marks do not support downsampling or references")
		return
	}
	request.MaxSamples = s.maxQuerySamples
	request.MaxReadSamples = s.maxReadSamples
	result, err := s.services.QuerySignal(r.Context(), request)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var qualityMarks interface{}
	if qualityRequested {
		if result.DataType != "int16" && result.DataType != "physical" {
			writeError(w, http.StatusBadRequest, "quality filtering and marks require int16 or physical data")
			return
		}
		marks, blocked, qualityOK := s.qualityMarksForChannelQuery(
			w, r, studyID, channelID, request.UseIndex, request.StartIndex, request.EndIndex,
			request.StartTimeUS, request.EndTimeUS,
		)
		if !qualityOK || blocked {
			return
		}
		qualityMarks = marks
	}
	response := map[string]interface{}{
		"study_id": studyID, "channel_id": result.ChannelID,
		"sample_count": result.SampleCount, "data_type": result.DataType,
		"samples": result.Samples,
	}
	if len(result.Spans) > 0 {
		response["spans"] = result.Spans
	}
	if result.Unit != "" {
		response["unit"] = result.Unit
	}
	if len(result.References) > 0 {
		response["references"] = result.References
	}
	if result.DownsampleFactor > 0 {
		response["downsample_factor"] = result.DownsampleFactor
		response["effective_sample_rate"] = result.EffectiveSampleRate
	}
	if qualityMarks != nil {
		response["quality_annotations"] = qualityMarks
	}
	s.auditRequest(r, audit.ActionQueryChannel, studyID, map[string]interface{}{
		"channel_id": channelID, "idx_start": request.StartIndex, "idx_end": request.EndIndex,
		"sample_count": result.SampleCount, "data_type": result.DataType,
	})
	writeJSON(w, http.StatusOK, response)
}

func signalQueryFromRequest(r *http.Request, studyID string, channelID uint16) (application.SignalQuery, error) {
	values := r.URL.Query()
	request := application.SignalQuery{
		StudyID: studyID, ChannelID: channelID,
		Physical:         values.Get("physical") == "1" || strings.EqualFold(values.Get("physical"), "true"),
		DownsampleMethod: values.Get("method"),
	}
	var err error
	if value := values.Get("start"); value != "" {
		request.StartTimeUS, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return request, err
		}
	}
	if value := values.Get("end"); value != "" {
		request.EndTimeUS, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return request, err
		}
	}
	if value := values.Get("idx_start"); value != "" {
		request.StartIndex, err = strconv.ParseUint(value, 10, 64)
		request.UseIndex = true
		if err != nil {
			return request, err
		}
	}
	if value := values.Get("idx_end"); value != "" {
		request.EndIndex, err = strconv.ParseUint(value, 10, 64)
		request.UseIndex = true
		if err != nil {
			return request, err
		}
	}
	if request.UseIndex && (values.Has("start") || values.Has("end")) {
		return request, fmt.Errorf("index and time ranges cannot be combined")
	}
	request.References, err = parseReferenceQuery(values)
	if err != nil {
		return request, err
	}
	if value := values.Get("downsample"); value != "" {
		request.Downsample, err = strconv.Atoi(value)
		if err != nil || request.Downsample < 1 {
			return request, strconv.ErrSyntax
		}
	}
	return request, nil
}
