package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/audit"
)

type eventsWriteRequest struct {
	Events []domain.Event `json:"events"`
}

// handleReadEventsHTTP godoc
// @Summary      Query study events
// @Description  Query events by time, channel, code, type, trial, or source
// @Tags         events
// @Produce      json
// @Param        studyID  path   string  true   "Study ID"
// @Param        start    query  int     false  "Start timestamp in microseconds"
// @Param        end      query  int     false  "End timestamp in microseconds"
// @Param        channel  query  int     false  "Channel ID"
// @Param        code     query  string  false  "Event code prefix"
// @Param        type     query  string  false  "Event type"
// @Param        trial_id query  string  false  "Trial ID"
// @Param        source   query  string  false  "Event source"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/events [get]
func (s *databaseScope) handleReadEventsHTTP(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	filter := domain.QueryEventsFilter{}
	if v := q.Get("start"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid start")
			return
		}
		filter.StartUS = n
	}
	if v := q.Get("end"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid end")
			return
		}
		filter.EndUS = n
	}
	if v := q.Get("channel"); v != "" {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid channel")
			return
		}
		ch := uint16(n)
		filter.ChannelID = &ch
	}
	filter.CodePrefix = q.Get("code")
	filter.Type = q.Get("type")
	if filter.Type == "" {
		filter.Type = q.Get("event_type")
	}
	filter.TrialID = q.Get("trial_id")
	filter.Source = q.Get("source")

	events, err := s.services.QueryEvents(r.Context(), studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	detail := map[string]interface{}{
		"count":    len(events),
		"start_us": filter.StartUS,
		"end_us":   filter.EndUS,
		"code":     filter.CodePrefix,
		"type":     filter.Type,
		"trial_id": filter.TrialID,
		"source":   filter.Source,
	}
	if filter.ChannelID != nil {
		detail["channel_id"] = *filter.ChannelID
	}
	s.auditRequest(r, audit.ActionQueryEvents, studyID, detail)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id": studyID,
		"count":    len(events),
		"events":   events,
	})
}

// handleWriteEventsHTTP godoc
// @Summary      Append study events
// @Description  Append a batch of normalized events to a study
// @Tags         events
// @Accept       json
// @Produce      json
// @Param        studyID  path  string              true  "Study ID"
// @Param        request  body  eventsWriteRequest  true  "Events to append"
// @Success      201  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/events [post]
func (s *databaseScope) handleWriteEventsHTTP(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	defer r.Body.Close()

	var req eventsWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid events JSON")
		return
	}
	if len(req.Events) == 0 {
		writeError(w, http.StatusBadRequest, "events is required")
		return
	}
	if err := s.services.AppendEvents(r.Context(), studyID, req.Events); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, audit.ActionWriteEvents, studyID, map[string]interface{}{
		"count": len(req.Events),
	})
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"status":   "ok",
		"study_id": studyID,
		"count":    len(req.Events),
	})
}

// handleReplaceEventsHTTP godoc
// @Summary      Replace study events
// @Description Atomically replace all normalized events attached to a study; an empty list clears them
// @Tags         events
// @Accept       json
// @Produce      json
// @Param        studyID    path  string              true  "Study ID"
// @Param        databaseID path  string              true  "Database ID"
// @Param        request    body  eventsWriteRequest  true  "Complete replacement event list"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/events [put]
func (s *databaseScope) handleReplaceEventsHTTP(w http.ResponseWriter, r *http.Request) {
	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	defer r.Body.Close()

	var req eventsWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid events JSON")
		return
	}
	if req.Events == nil {
		writeError(w, http.StatusBadRequest, "events is required")
		return
	}
	if err := s.services.ReplaceEvents(r.Context(), studyID, req.Events); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionReplaceEvents, studyID, map[string]interface{}{
		"count": len(req.Events),
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "ok",
		"study_id": studyID,
		"count":    len(req.Events),
	})
}

// handleExportChannelArrow exports channel data as Apache Arrow IPC stream.
// @Summary      Export channel as Arrow
// @Description  Export a channel sample-index range as an Apache Arrow IPC stream
// @Tags         channels
// @Produce      application/vnd.apache.arrow.stream
// @Param        studyID   path   string  true   "Study ID"
// @Param        channelID path   int     true   "Channel ID"
// @Param        idx_start query  int     false  "Start sample index"
// @Param        idx_end   query  int     false  "End sample index"
// @Success      200  {file}    binary
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/channels/{channelID}/arrow [get]
func (s *databaseScope) handleExportChannelArrow(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	var startIndex, endIndex uint64
	if v := q.Get("idx_start"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid idx_start")
			return
		}
		startIndex = n
	}
	if v := q.Get("idx_end"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid idx_end")
			return
		}
		endIndex = n
	}
	result, err := s.services.QueryChannelExport(r.Context(), application.ChannelExportQuery{
		StudyID: studyID, ChannelID: channelID,
		StartIndex: startIndex, EndIndex: endIndex,
		MaxSamples: s.maxQuerySamples,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	data, err := encodeChannelArrow(result)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, audit.ActionExportArrow, studyID, map[string]interface{}{
		"channel_id": channelID,
		"idx_start":  result.StartIndex,
		"idx_end":    result.EndIndex,
		"bytes":      len(data),
	})
	w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleAdminCompact triggers L0→L1 and L1→L2 compaction for a study.
// @Summary      Compact a study
// @Description  Trigger storage compaction for one study
// @Tags         admin
// @Produce      json
// @Param        study_id  query  string  true  "Study ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/compact [post]
func (s *databaseScope) handleAdminCompact(w http.ResponseWriter, r *http.Request) {
	studyID := r.URL.Query().Get("study_id")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	if err := s.services.CompactStudy(r.Context(), studyID); err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, audit.ActionCompactStudy, studyID, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "study_id": studyID})
}
