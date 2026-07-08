package api

import (
	"net/http"
	"strconv"

	"github.com/eegdb/eegdb/pkg/common"
)

// handleQueryEvents returns study events filtered by query parameters.
func (s *Server) handleQueryEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID := extractStudyIDFromPath(r.URL.Path, "/events")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	q := r.URL.Query()
	filter := common.QueryEventsFilter{}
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

	events, err := s.database.QueryEvents(studyID, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	detail := map[string]interface{}{
		"count":    len(events),
		"start_us": filter.StartUS,
		"end_us":   filter.EndUS,
		"code":     filter.CodePrefix,
	}
	if filter.ChannelID != nil {
		detail["channel_id"] = *filter.ChannelID
	}
	s.auditRequest(r, "query_events", studyID, detail)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id": studyID,
		"count":    len(events),
		"events":   events,
	})
}

// handleExportChannelArrow exports channel data as Apache Arrow IPC stream.
func (s *Server) handleExportChannelArrow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID, channelID, ok := extractStudyAndChannel(r.URL.Path)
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
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if endIndex == 0 {
		endIndex = study.EndIndex
	}
	data, err := exportChannelArrow(s.database, study, channelID, startIndex, endIndex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.auditRequest(r, "export_arrow", studyID, map[string]interface{}{
		"channel_id": channelID,
		"idx_start":  startIndex,
		"idx_end":    endIndex,
		"bytes":      len(data),
	})
	w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleAdminCompact triggers L0→L1 and L1→L2 compaction for a study.
func (s *Server) handleAdminCompact(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	studyID := r.URL.Query().Get("study_id")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	if err := s.database.CompactStudy(studyID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "study_id": studyID})
}
