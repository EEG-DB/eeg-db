package httpapi

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
)

type erpResponse struct {
	StudyID         string       `json:"study_id"`
	Count           int          `json:"count"`
	RejectedCount   int          `json:"rejected_count"`
	PreMS           int64        `json:"pre_ms"`
	PostMS          int64        `json:"post_ms"`
	SampleRate      float64      `json:"sample_rate"`
	TimeAxisMS      []float64    `json:"time_axis_ms"`
	Channels        []erpChannel `json:"channels"`
	Physical        bool         `json:"physical"`
	References      []uint16     `json:"references,omitempty"`
	BaselineStartMS *int64       `json:"baseline_start_ms,omitempty"`
	BaselineEndMS   *int64       `json:"baseline_end_ms,omitempty"`
}

type erpChannel struct {
	ChannelID   uint16    `json:"channel_id"`
	Count       int       `json:"count"`
	SampleCount int       `json:"sample_count"`
	Mean        []float64 `json:"mean"`
	Std         []float64 `json:"std"`
	SEM         []float64 `json:"sem"`
	Unit        string    `json:"unit,omitempty"`
	DataType    string    `json:"data_type"`
}

// handleQueryERP godoc
// @Summary      Query ERP aggregates
// @Description  Aggregate event-locked epochs into mean, standard deviation, and SEM
// @Tags         analysis
// @Produce      json
// @Param        studyID           path   string  true   "Study ID"
// @Param        pre_ms            query  int     true   "Milliseconds before each event"
// @Param        post_ms           query  int     true   "Milliseconds after each event"
// @Param        channels          query  string  false  "Comma-separated channel IDs"
// @Param        type              query  string  false  "Event type"
// @Param        code              query  string  false  "Event code prefix"
// @Param        trial_id          query  string  false  "Trial ID"
// @Param        source            query  string  false  "Event source"
// @Param        physical          query  bool    false  "Return physical values"
// @Param        reference         query  string  false  "Comma-separated reference channel IDs"
// @Param        reject_artifact   query  bool    false  "Reject epochs overlapping artifacts"
// @Param        baseline_start_ms query  int     false  "Baseline start relative to event"
// @Param        baseline_end_ms   query  int     false  "Baseline end relative to event"
// @Success      200  {object}  erpResponse
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{studyID}/erp [get]
func (s *HTTPServer) handleQueryERP(w http.ResponseWriter, r *http.Request) {
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	q := r.URL.Query()
	preMS, err := parseRequiredInt64(q.Get("pre_ms"), "pre_ms")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	postMS, err := parseRequiredInt64(q.Get("post_ms"), "post_ms")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if preMS < 0 || postMS <= 0 {
		writeError(w, http.StatusBadRequest, "pre_ms must be >= 0 and post_ms must be > 0")
		return
	}
	channelIDs, err := parseEpochChannelIDs(q.Get("channels"), study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sampleRate, err := commonSampleRate(study, channelIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	expectedSamples := int(float64(preMS+postMS) * sampleRate / 1000)
	if expectedSamples <= 0 {
		writeError(w, http.StatusBadRequest, "ERP window has no samples")
		return
	}
	if s.rejectIfQueryTooLarge(w, expectedSamples*len(channelIDs)) {
		return
	}

	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid reference param: "+err.Error())
		return
	}
	rejectArtifact := q.Get("reject_artifact") == "1" || strings.EqualFold(q.Get("reject_artifact"), "true")
	baselineStart, baselineEnd, err := parseBaselineMS(q.Get("baseline_start_ms"), q.Get("baseline_end_ms"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	filter := domain.QueryEventsFilter{
		Type:       firstNonEmpty(q.Get("type"), q.Get("event_type")),
		CodePrefix: q.Get("code"),
		TrialID:    q.Get("trial_id"),
		Source:     q.Get("source"),
	}
	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	artifacts := []domain.Event(nil)
	if rejectArtifact {
		artifacts, err = s.database.QueryEvents(studyID, domain.QueryEventsFilter{Type: domain.EventTypeArtifact})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	sums := make(map[uint16][]float64, len(channelIDs))
	sumSquares := make(map[uint16][]float64, len(channelIDs))
	channelCounts := make(map[uint16]int, len(channelIDs))
	meta := make(map[uint16]application.ChannelQueryResult, len(channelIDs))
	for _, cid := range channelIDs {
		sums[cid] = make([]float64, expectedSamples)
		sumSquares[cid] = make([]float64, expectedSamples)
	}
	accepted, rejected := 0, 0
	preUS, postUS := preMS*1000, postMS*1000
	for _, event := range events {
		startUS := event.Onset - preUS
		endUS := event.Onset + postUS
		if startUS < 0 {
			startUS = 0
		}
		if rejectArtifact && len(overlappingArtifacts(artifacts, startUS, endUS)) > 0 {
			rejected++
			continue
		}
		startIndex, endIndex := epochIndexRange(study, startUS, endUS, sampleRate)
		if int(endIndex-startIndex) != expectedSamples {
			continue
		}
		results, err := s.database.QueryChannelsByIndexContext(r.Context(), studyID, channelIDs, startIndex, endIndex, physical, referenceIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, result := range results {
			values, err := channelSamplesAsFloat64(result)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if len(values) != expectedSamples {
				continue
			}
			applyBaseline(values, baselineStart, baselineEnd, preMS, sampleRate)
			for i, value := range values {
				sums[result.ChannelID][i] += value
				sumSquares[result.ChannelID][i] += value * value
			}
			channelCounts[result.ChannelID]++
			meta[result.ChannelID] = result
		}
		accepted++
	}

	channels := make([]erpChannel, 0, len(channelIDs))
	for _, cid := range channelIDs {
		mean := sums[cid]
		std := make([]float64, len(mean))
		sem := make([]float64, len(mean))
		count := channelCounts[cid]
		if count > 0 {
			for i := range mean {
				mean[i] /= float64(count)
				if count > 1 {
					variance := (sumSquares[cid][i] - float64(count)*mean[i]*mean[i]) / float64(count-1)
					if variance < 0 && variance > -1e-9 {
						variance = 0
					}
					if variance > 0 {
						std[i] = math.Sqrt(variance)
						sem[i] = std[i] / math.Sqrt(float64(count))
					}
				}
			}
		}
		resultMeta := meta[cid]
		channels = append(channels, erpChannel{
			ChannelID:   cid,
			Count:       count,
			SampleCount: len(mean),
			Mean:        mean,
			Std:         std,
			SEM:         sem,
			Unit:        resultMeta.Unit,
			DataType:    firstNonEmpty(resultMeta.DataType, "float64"),
		})
	}
	resp := erpResponse{
		StudyID:         studyID,
		Count:           accepted,
		RejectedCount:   rejected,
		PreMS:           preMS,
		PostMS:          postMS,
		SampleRate:      sampleRate,
		TimeAxisMS:      erpTimeAxis(preMS, expectedSamples, sampleRate),
		Channels:        channels,
		Physical:        physical,
		References:      referenceIDs,
		BaselineStartMS: baselineStart,
		BaselineEndMS:   baselineEnd,
	}
	s.auditRequest(r, "query_erp", studyID, map[string]interface{}{
		"count":          accepted,
		"rejected_count": rejected,
		"channels":       channelIDs,
		"pre_ms":         preMS,
		"post_ms":        postMS,
		"physical":       physical,
		"references":     referenceIDs,
		"event_type":     filter.Type,
		"event_code":     filter.CodePrefix,
	})
	writeJSON(w, http.StatusOK, resp)
}

func parseBaselineMS(startValue, endValue string) (*int64, *int64, error) {
	if startValue == "" && endValue == "" {
		return nil, nil, nil
	}
	if startValue == "" || endValue == "" {
		return nil, nil, fmt.Errorf("baseline_start_ms and baseline_end_ms must be provided together")
	}
	start, err := strconv.ParseInt(startValue, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid baseline_start_ms")
	}
	end, err := strconv.ParseInt(endValue, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid baseline_end_ms")
	}
	if end <= start {
		return nil, nil, fmt.Errorf("baseline_end_ms must be > baseline_start_ms")
	}
	return &start, &end, nil
}

func channelSamplesAsFloat64(result application.ChannelQueryResult) ([]float64, error) {
	switch samples := result.Samples.(type) {
	case []float64:
		return append([]float64(nil), samples...), nil
	case []int16:
		out := make([]float64, len(samples))
		for i, sample := range samples {
			out[i] = float64(sample)
		}
		return out, nil
	case []int:
		out := make([]float64, len(samples))
		for i, sample := range samples {
			out[i] = float64(sample)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported ERP sample type %T", result.Samples)
	}
}

func applyBaseline(values []float64, startMS, endMS *int64, preMS int64, sampleRate float64) {
	if startMS == nil || endMS == nil || len(values) == 0 {
		return
	}
	start := int(float64(*startMS+preMS) * sampleRate / 1000)
	end := int(float64(*endMS+preMS) * sampleRate / 1000)
	if start < 0 {
		start = 0
	}
	if end > len(values) {
		end = len(values)
	}
	if end <= start {
		return
	}
	sum := 0.0
	for _, value := range values[start:end] {
		sum += value
	}
	baseline := sum / float64(end-start)
	for i := range values {
		values[i] -= baseline
	}
}

func erpTimeAxis(preMS int64, samples int, sampleRate float64) []float64 {
	out := make([]float64, samples)
	for i := range out {
		out[i] = -float64(preMS) + float64(i)*1000/sampleRate
	}
	return out
}
