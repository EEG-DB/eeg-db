package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/audit"
)

// handleQueryMultiChannel queries multiple channels: GET .../channels/data?ids=0,1,2
// @Summary      Query multiple channels
// @Description  Read aligned sample-index ranges from multiple channels
// @Tags         channels
// @Produce      json
// @Param        studyID   path   string  true   "Study ID"
// @Param        ids       query  string  true   "Comma-separated channel IDs"
// @Param        idx_start query  int     false  "Start sample index"
// @Param        idx_end   query  int     false  "End sample index"
// @Param        physical  query  bool    false  "Return physical values"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/channels/data [get]
func (s *databaseScope) handleQueryMultiChannel(w http.ResponseWriter, r *http.Request) {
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
	idsStr := q.Get("ids")
	if idsStr == "" {
		writeError(w, http.StatusBadRequest, "ids query param required (e.g. ids=0,1,2)")
		return
	}
	var channelIDs []uint16
	for _, part := range strings.Split(idsStr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid channel id: "+part)
			return
		}
		channelIDs = append(channelIDs, uint16(id))
	}
	if len(channelIDs) == 0 {
		writeError(w, http.StatusBadRequest, "no channel ids")
		return
	}

	startIndex, endIndex, err := parseIndexRangeQuery(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	if err := validateReadOptions(q); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.services.QuerySignals(r.Context(), application.MultiSignalQuery{
		StudyID: studyID, ChannelIDs: channelIDs,
		StartIndex: startIndex, EndIndex: endIndex,
		Physical:   physical,
		MaxSamples: s.maxQuerySamples,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	s.auditRequest(r, audit.ActionQueryChannels, studyID, map[string]interface{}{
		"channel_ids":  channelIDs,
		"idx_start":    result.StartIndex,
		"idx_end":      result.EndIndex,
		"sample_count": result.SampleCount,
		"physical":     physical,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id": studyID,
		"channels": result.Channels,
	})
}

func parseIndexRangeQuery(q url.Values) (startIndex, endIndex uint64, err error) {
	get := func(key string) string {
		if v, ok := q[key]; ok && len(v) > 0 {
			return v[0]
		}
		return ""
	}
	if s := get("idx_start"); s != "" {
		startIndex, err = strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, err
		}
	}
	if s := get("idx_end"); s != "" {
		endIndex, err = strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, err
		}
	}
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return startIndex, endIndex, nil
}

// Reject legacy transforms explicitly so callers never mistake raw data for processed samples.
func validateReadOptions(q url.Values) error {
	for _, key := range []string{"reference", "ref", "references", "downsample", "method", "quality_filter", "include_quality_marks"} {
		if q.Has(key) {
			return fmt.Errorf("%s is no longer supported on signal reads, use Studio or query quality annotations separately", key)
		}
	}
	return nil
}
