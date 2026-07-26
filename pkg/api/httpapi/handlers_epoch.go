package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
)

type epochResponse struct {
	StudyID       string        `json:"study_id"`
	Count         int           `json:"count"`
	PreMS         int64         `json:"pre_ms"`
	PostMS        int64         `json:"post_ms"`
	Channels      []uint16      `json:"channels"`
	Physical      bool          `json:"physical"`
	References    []uint16      `json:"references,omitempty"`
	RejectedCount int           `json:"rejected_count"`
	ArtifactAware bool          `json:"artifact_aware"`
	Epochs        []epochWindow `json:"epochs"`
}

type epochWindow struct {
	Event          domain.Event                     `json:"event"`
	StartUS        int64                            `json:"start_us"`
	EndUS          int64                            `json:"end_us"`
	StartIndex     uint64                           `json:"idx_start"`
	EndIndex       uint64                           `json:"idx_end"`
	HasArtifact    bool                             `json:"has_artifact"`
	Artifacts      []domain.Event                   `json:"artifacts,omitempty"`
	ChannelResults []application.ChannelQueryResult `json:"channels"`
}

// handleQueryEpochs godoc
// @Summary      Query event-locked epochs
// @Description  Read multi-channel windows around matching study events
// @Tags         analysis
// @Produce      json
// @Param        studyID          path   string  true   "Study ID"
// @Param        pre_ms           query  int     true   "Milliseconds before each event"
// @Param        post_ms          query  int     true   "Milliseconds after each event"
// @Param        channels         query  string  false  "Comma-separated channel IDs"
// @Param        type             query  string  false  "Event type"
// @Param        code             query  string  false  "Event code prefix"
// @Param        trial_id         query  string  false  "Trial ID"
// @Param        source           query  string  false  "Event source"
// @Param        physical         query  bool    false  "Return physical values"
// @Param        reference        query  string  false  "Comma-separated reference channel IDs"
// @Param        reject_artifact  query  bool    false  "Reject epochs overlapping artifacts"
// @Param        include_artifacts query bool    false  "Include overlapping artifact events"
// @Success      200  {object}  epochResponse
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/studies/{studyID}/epochs [get]
func (s *HTTPServer) handleQueryEpochs(w http.ResponseWriter, r *http.Request) {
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
	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid reference param: "+err.Error())
		return
	}
	rejectArtifact := q.Get("reject_artifact") == "1" || strings.EqualFold(q.Get("reject_artifact"), "true")
	artifactAware := rejectArtifact || q.Get("include_artifacts") == "1" || strings.EqualFold(q.Get("include_artifacts"), "true")

	filter := domain.QueryEventsFilter{
		Type:       firstNonEmpty(q.Get("type"), q.Get("event_type")),
		CodePrefix: q.Get("code"),
		TrialID:    q.Get("trial_id"),
		Source:     q.Get("source"),
	}
	if v := q.Get("start"); v != "" {
		filter.StartUS, err = strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid start")
			return
		}
	}
	if v := q.Get("end"); v != "" {
		filter.EndUS, err = strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid end")
			return
		}
	}

	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(events) == 0 {
		writeJSON(w, http.StatusOK, epochResponse{
			StudyID:       studyID,
			PreMS:         preMS,
			PostMS:        postMS,
			Channels:      channelIDs,
			Physical:      physical,
			References:    referenceIDs,
			ArtifactAware: artifactAware,
		})
		return
	}

	artifacts := []domain.Event(nil)
	if artifactAware {
		artifacts, err = s.database.QueryEvents(studyID, domain.QueryEventsFilter{Type: domain.EventTypeArtifact})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	epochs := make([]epochWindow, 0, len(events))
	rejected := 0
	totalSamples := 0
	preUS := preMS * 1000
	postUS := postMS * 1000
	for _, event := range events {
		startUS := event.Onset - preUS
		endUS := event.Onset + postUS
		if startUS < 0 {
			startUS = 0
		}
		matchingArtifacts := overlappingArtifacts(artifacts, startUS, endUS)
		if rejectArtifact && len(matchingArtifacts) > 0 {
			rejected++
			continue
		}
		startIndex, endIndex := epochIndexRange(study, startUS, endUS, sampleRate)
		if endIndex <= startIndex {
			continue
		}
		if s.rejectIndexWindowTooLarge(w, startIndex, endIndex, len(channelIDs)) {
			return
		}
		results, err := s.database.QueryChannelsByIndexContext(r.Context(), studyID, channelIDs, startIndex, endIndex, physical, referenceIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, result := range results {
			totalSamples += result.SampleCount
		}
		if s.rejectIfQueryTooLarge(w, totalSamples) {
			return
		}
		epochs = append(epochs, epochWindow{
			Event:          event,
			StartUS:        startUS,
			EndUS:          endUS,
			StartIndex:     startIndex,
			EndIndex:       endIndex,
			HasArtifact:    len(matchingArtifacts) > 0,
			Artifacts:      matchingArtifacts,
			ChannelResults: results,
		})
	}

	s.auditRequest(r, "query_epochs", studyID, map[string]interface{}{
		"count":          len(epochs),
		"rejected_count": rejected,
		"pre_ms":         preMS,
		"post_ms":        postMS,
		"channels":       channelIDs,
		"physical":       physical,
		"references":     referenceIDs,
		"artifact_aware": artifactAware,
		"event_type":     filter.Type,
		"event_code":     filter.CodePrefix,
		"event_trial_id": filter.TrialID,
		"event_source":   filter.Source,
		"sample_count":   totalSamples,
	})
	writeJSON(w, http.StatusOK, epochResponse{
		StudyID:       studyID,
		Count:         len(epochs),
		PreMS:         preMS,
		PostMS:        postMS,
		Channels:      channelIDs,
		Physical:      physical,
		References:    referenceIDs,
		RejectedCount: rejected,
		ArtifactAware: artifactAware,
		Epochs:        epochs,
	})
}

func parseRequiredInt64(value, name string) (int64, error) {
	if value == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return n, nil
}

func parseEpochChannelIDs(value string, study *domain.Study) ([]uint16, error) {
	if value == "" {
		if len(study.Channels) == 0 {
			return nil, fmt.Errorf("channels is required")
		}
		return []uint16{study.Channels[0].ChannelID}, nil
	}
	parts := strings.Split(value, ",")
	out := make([]uint16, 0, len(parts))
	seen := make(map[uint16]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid channel id: %s", part)
		}
		cid := uint16(id)
		if _, ok := seen[cid]; ok {
			continue
		}
		if _, ok := findChannel(study, cid); !ok {
			return nil, fmt.Errorf("channel %d not found", cid)
		}
		seen[cid] = struct{}{}
		out = append(out, cid)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("channels is required")
	}
	return out, nil
}

func commonSampleRate(study *domain.Study, channelIDs []uint16) (float64, error) {
	var rate float64
	for _, cid := range channelIDs {
		ch, ok := findChannel(study, cid)
		if !ok {
			return 0, fmt.Errorf("channel %d not found", cid)
		}
		if ch.SampleRate <= 0 {
			return 0, fmt.Errorf("channel %d sample_rate is required", cid)
		}
		if rate == 0 {
			rate = ch.SampleRate
			continue
		}
		if ch.SampleRate != rate {
			return 0, fmt.Errorf("epoch query requires selected channels to share sample_rate")
		}
	}
	return rate, nil
}

func findChannel(study *domain.Study, channelID uint16) (domain.ChannelDef, bool) {
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			return ch, true
		}
	}
	return domain.ChannelDef{}, false
}

func epochIndexRange(study *domain.Study, startUS, endUS int64, sampleRate float64) (uint64, uint64) {
	originUS := int64(0)
	if !study.RecordStartTime.IsZero() {
		originUS = study.RecordStartTime.UnixMicro()
	}
	relStart := startUS - originUS
	relEnd := endUS - originUS
	if relStart < 0 {
		relStart = 0
	}
	if relEnd < 0 {
		relEnd = 0
	}
	startIndex := uint64(float64(relStart) * sampleRate / 1e6)
	endIndex := uint64(float64(relEnd) * sampleRate / 1e6)
	return startIndex, endIndex
}

func overlappingArtifacts(artifacts []domain.Event, startUS, endUS int64) []domain.Event {
	if len(artifacts) == 0 {
		return nil
	}
	out := make([]domain.Event, 0)
	for _, artifact := range artifacts {
		artifactEnd := artifact.EndUS()
		if artifactEnd == artifact.Onset {
			artifactEnd = artifact.Onset + 1
		}
		if artifact.Onset < endUS && artifactEnd > startUS {
			out = append(out, artifact)
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
