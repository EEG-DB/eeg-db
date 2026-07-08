package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
)

// handleQueryMultiChannel queries multiple channels: GET .../channels/data?ids=0,1,2
func (s *Server) handleQueryMultiChannel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID, ok := extractStudyIDFromChannelsDataPath(r.URL.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid path")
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
	if s.rejectIndexWindowTooLarge(w, startIndex, endIndex, len(channelIDs)) {
		return
	}

	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	results, err := s.database.QueryChannelsByIndex(studyID, channelIDs, startIndex, endIndex, physical, referenceIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	totalSamples := 0
	for _, res := range results {
		totalSamples += res.SampleCount
	}
	if s.rejectIfQueryTooLarge(w, totalSamples) {
		return
	}

	s.auditRequest(r, "query_channels", studyID, map[string]interface{}{
		"channel_ids":   channelIDs,
		"idx_start":     startIndex,
		"idx_end":       endIndex,
		"sample_count":  totalSamples,
		"physical":      physical,
		"reference_ids": referenceIDs,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id": studyID,
		"channels": results,
	})
}

func extractStudyIDFromChannelsDataPath(path string) (string, bool) {
	// /api/v1/studies/{id}/channels/data
	const prefix = "/api/v1/studies/"
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	rest := path[len(prefix):]
	idx := strings.Index(rest, "/channels/data")
	if idx <= 0 {
		return "", false
	}
	return rest[:idx], true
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

func parseReferenceQuery(q url.Values) ([]uint16, error) {
	refStr := q.Get("reference")
	if refStr == "" {
		refStr = q.Get("ref")
	}
	if refStr == "" {
		return nil, nil
	}
	parts := strings.Split(refStr, ",")
	ids := make([]uint16, 0, len(parts))
	seen := make(map[uint16]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return nil, err
		}
		refID := uint16(id)
		if _, ok := seen[refID]; ok {
			continue
		}
		seen[refID] = struct{}{}
		ids = append(ids, refID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, nil
}

func physicalResponse(study *common.Study, channelID uint16, samples []int16) map[string]interface{} {
	physMin, physMax := -500.0, 500.0
	unit := "uV"
	for _, ch := range study.Channels {
		if ch.ChannelID == channelID {
			physMin, physMax = ch.PhysicalMin, ch.PhysicalMax
			if ch.Unit != "" {
				unit = ch.Unit
			}
			break
		}
	}
	phys := common.Int16SamplesToPhysical(samples, physMin, physMax)
	return map[string]interface{}{
		"sample_count": len(phys),
		"data_type":    "physical",
		"unit":         unit,
		"samples":      phys,
	}
}
