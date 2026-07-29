package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/domain"
)

// handleQueryMultiPSD is the unified PSD endpoint:
// GET /api/v1/studies/{study_id}/psd?channels=0,1&idx_start=...&idx_end=...
//
// Single-channel and multi-channel PSD deliberately use the same response
// shape. Each channel owns its own Welch result so callers can compare band
// power across channels without learning multiple API formats.
// @Summary      Query PSD and band power
// @Description  Compute Welch PSD and EEG band-power summaries for one or more channels
// @Tags         analysis
// @Produce      json
// @Param        studyID    path   string  true   "Study ID"
// @Param        channels   query  string  false  "Comma-separated channel IDs"
// @Param        idx_start  query  int     false  "Start sample index"
// @Param        idx_end    query  int     false  "End sample index"
// @Param        physical   query  bool    false  "Convert digital samples to physical values"
// @Param        reference  query  string  false  "Comma-separated reference channel IDs"
// @Param        window_sec query  number  false  "Welch window length in seconds" default(2)
// @Param        overlap    query  number  false  "Window overlap ratio" default(0.5)
// @Param        fmin       query  number  false  "Minimum frequency"
// @Param        fmax       query  number  false  "Maximum frequency"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/psd [get]
func (s *databaseScope) handleQueryMultiPSD(w http.ResponseWriter, r *http.Request) {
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
	study, err := s.services.GetStudyMetadata(r.Context(), studyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	params, err := parsePSDParams(r, study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	channelIDs, err := parseEpochChannelIDs(r.URL.Query().Get("channels"), study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.rejectIndexWindowTooLarge(w, params.StartIndex, params.EndIndex, len(channelIDs)) {
		return
	}
	channels, err := application.ComputePSDChannels(r.Context(), s.services.SignalReadService, studyID, study, channelIDs, params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.auditRequest(r, "query_multi_psd", studyID, map[string]interface{}{
		"channels":   channelIDs,
		"idx_start":  params.StartIndex,
		"idx_end":    params.EndIndex,
		"physical":   params.Physical,
		"references": params.References,
		"window_sec": params.WindowSec,
		"overlap":    params.Overlap,
		"fmin":       params.FMin,
		"fmax":       params.FMax,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id":   studyID,
		"idx_start":  params.StartIndex,
		"idx_end":    params.EndIndex,
		"physical":   params.Physical,
		"references": params.References,
		"channels":   channels,
	})
}

func parseFloatQuery(value string, fallback float64) (float64, error) {
	if value == "" {
		return fallback, nil
	}
	return strconv.ParseFloat(value, 64)
}

func parsePSDParams(r *http.Request, study *domain.StudyMetadata) (application.PSDParams, error) {
	q := r.URL.Query()
	startIndex, endIndex, err := parseIndexRangeQuery(q)
	if err != nil {
		return application.PSDParams{}, err
	}
	if endIndex == ^uint64(0) {
		endIndex = study.EndIndex
	}
	if endIndex <= startIndex {
		return application.PSDParams{}, fmt.Errorf("idx_end must be > idx_start")
	}
	windowSec, err := parseFloatQuery(q.Get("window_sec"), 2)
	if err != nil {
		return application.PSDParams{}, err
	}
	overlap, err := parseFloatQuery(q.Get("overlap"), 0.5)
	if err != nil {
		return application.PSDParams{}, err
	}
	fmin, err := parseFloatQuery(q.Get("fmin"), 0)
	if err != nil {
		return application.PSDParams{}, err
	}
	fmax, err := parseFloatQuery(q.Get("fmax"), 0)
	if err != nil {
		return application.PSDParams{}, err
	}
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		return application.PSDParams{}, err
	}
	return application.PSDParams{
		StartIndex: startIndex,
		EndIndex:   endIndex,
		Physical:   q.Get("physical") == "1" || strings.EqualFold(q.Get("physical"), "true"),
		References: referenceIDs,
		WindowSec:  windowSec,
		Overlap:    overlap,
		FMin:       fmin,
		FMax:       fmax,
	}, nil
}
