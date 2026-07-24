package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/query"
)

func (s *Server) handleQueryPSD(w http.ResponseWriter, r *http.Request) {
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
	study, err := s.database.GetStudy(studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ch, ok := findChannel(study, channelID)
	if !ok {
		writeError(w, http.StatusBadRequest, "channel not found")
		return
	}
	if ch.DataType != common.DataTypeADC_RAW_INT16 {
		writeError(w, http.StatusBadRequest, "psd currently supports int16 channels")
		return
	}

	q := r.URL.Query()
	startIndex, endIndex, err := parseIndexRangeQuery(q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if endIndex == ^uint64(0) {
		endIndex = study.EndIndex
	}
	if endIndex <= startIndex {
		writeError(w, http.StatusBadRequest, "idx_end must be > idx_start")
		return
	}
	if s.rejectIndexWindowTooLarge(w, startIndex, endIndex, 1) {
		return
	}
	samples, err := s.database.QueryChannelByIndex(studyID, channelID, startIndex, endIndex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(samples) < 2 {
		writeError(w, http.StatusBadRequest, "at least two samples are required")
		return
	}

	physical := q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true")
	values := make([]float64, len(samples))
	if physical {
		values = common.Int16SamplesToPhysical(samples, ch.PhysicalMin, ch.PhysicalMax)
	} else {
		for i, sample := range samples {
			values[i] = float64(sample)
		}
	}

	windowSec, err := parseFloatQuery(q.Get("window_sec"), 2)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid window_sec")
		return
	}
	overlap, err := parseFloatQuery(q.Get("overlap"), 0.5)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid overlap")
		return
	}
	fmin, err := parseFloatQuery(q.Get("fmin"), 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid fmin")
		return
	}
	fmax, err := parseFloatQuery(q.Get("fmax"), 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid fmax")
		return
	}
	psd, err := query.WelchPSD(values, ch.SampleRate, windowSec, overlap, fmin, fmax)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.auditRequest(r, "query_psd", studyID, map[string]interface{}{
		"channel_id":   channelID,
		"idx_start":    startIndex,
		"idx_end":      endIndex,
		"sample_count": len(samples),
		"physical":     physical,
		"window_sec":   windowSec,
		"overlap":      overlap,
		"fmin":         fmin,
		"fmax":         fmax,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id":     studyID,
		"channel_id":   channelID,
		"idx_start":    startIndex,
		"idx_end":      endIndex,
		"sample_count": len(samples),
		"physical":     physical,
		"unit":         channelUnit(ch, physical),
		"psd":          psd,
	})
}

func parseFloatQuery(value string, fallback float64) (float64, error) {
	if value == "" {
		return fallback, nil
	}
	return strconv.ParseFloat(value, 64)
}

func channelUnit(ch common.ChannelDef, physical bool) string {
	if !physical {
		return "digital"
	}
	if ch.Unit != "" {
		return ch.Unit
	}
	return "uV"
}
