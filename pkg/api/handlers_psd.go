package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/query"
)

type psdParams struct {
	StartIndex uint64
	EndIndex   uint64
	Physical   bool
	References []uint16
	WindowSec  float64
	Overlap    float64
	FMin       float64
	FMax       float64
}

type psdChannel struct {
	ChannelID   uint16          `json:"channel_id"`
	SampleCount int             `json:"sample_count"`
	Unit        string          `json:"unit"`
	DataType    string          `json:"data_type"`
	PSD         query.PSDResult `json:"psd"`
}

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
	params, err := parsePSDParams(r, study)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.rejectIndexWindowTooLarge(w, params.StartIndex, params.EndIndex, 1) {
		return
	}
	channels, err := s.computePSDChannels(studyID, study, []uint16{channelID}, params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ch := channels[0]

	s.auditRequest(r, "query_psd", studyID, map[string]interface{}{
		"channel_id":   channelID,
		"idx_start":    params.StartIndex,
		"idx_end":      params.EndIndex,
		"sample_count": ch.SampleCount,
		"physical":     params.Physical,
		"references":   params.References,
		"window_sec":   params.WindowSec,
		"overlap":      params.Overlap,
		"fmin":         params.FMin,
		"fmax":         params.FMax,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"study_id":     studyID,
		"channel_id":   channelID,
		"idx_start":    params.StartIndex,
		"idx_end":      params.EndIndex,
		"sample_count": ch.SampleCount,
		"physical":     params.Physical,
		"references":   params.References,
		"unit":         ch.Unit,
		"data_type":    ch.DataType,
		"psd":          ch.PSD,
	})
}

func (s *Server) handleQueryMultiPSD(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()

	studyID := extractStudyIDFromPath(r.URL.Path, "/psd")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}
	study, err := s.database.GetStudy(studyID)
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
	channels, err := s.computePSDChannels(studyID, study, channelIDs, params)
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

func parsePSDParams(r *http.Request, study *common.Study) (psdParams, error) {
	q := r.URL.Query()
	startIndex, endIndex, err := parseIndexRangeQuery(q)
	if err != nil {
		return psdParams{}, err
	}
	if endIndex == ^uint64(0) {
		endIndex = study.EndIndex
	}
	if endIndex <= startIndex {
		return psdParams{}, fmt.Errorf("idx_end must be > idx_start")
	}
	windowSec, err := parseFloatQuery(q.Get("window_sec"), 2)
	if err != nil {
		return psdParams{}, err
	}
	overlap, err := parseFloatQuery(q.Get("overlap"), 0.5)
	if err != nil {
		return psdParams{}, err
	}
	fmin, err := parseFloatQuery(q.Get("fmin"), 0)
	if err != nil {
		return psdParams{}, err
	}
	fmax, err := parseFloatQuery(q.Get("fmax"), 0)
	if err != nil {
		return psdParams{}, err
	}
	referenceIDs, err := parseReferenceQuery(q)
	if err != nil {
		return psdParams{}, err
	}
	return psdParams{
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

func (s *Server) computePSDChannels(studyID string, study *common.Study, channelIDs []uint16, params psdParams) ([]psdChannel, error) {
	for _, channelID := range channelIDs {
		ch, ok := findChannel(study, channelID)
		if !ok {
			return nil, fmt.Errorf("channel %d not found", channelID)
		}
		if ch.DataType != common.DataTypeADC_RAW_INT16 {
			return nil, fmt.Errorf("psd currently supports int16 channels")
		}
	}
	results, err := s.database.QueryChannelsByIndex(studyID, channelIDs, params.StartIndex, params.EndIndex, params.Physical, params.References)
	if err != nil {
		return nil, err
	}
	channels := make([]psdChannel, 0, len(results))
	for _, result := range results {
		values, err := channelSamplesAsFloat64(result)
		if err != nil {
			return nil, err
		}
		if len(values) < 2 {
			return nil, fmt.Errorf("at least two samples are required")
		}
		ch, _ := findChannel(study, result.ChannelID)
		psd, err := query.WelchPSD(values, ch.SampleRate, params.WindowSec, params.Overlap, params.FMin, params.FMax)
		if err != nil {
			return nil, err
		}
		channels = append(channels, psdChannel{
			ChannelID:   result.ChannelID,
			SampleCount: len(values),
			Unit:        firstNonEmpty(result.Unit, channelUnit(ch, params.Physical || len(params.References) > 0)),
			DataType:    firstNonEmpty(result.DataType, "int16"),
			PSD:         psd,
		})
	}
	return channels, nil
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
