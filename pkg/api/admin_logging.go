package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/eegdb/eegdb/pkg/common"
)

type loggingSettingsResponse struct {
	Level           string `json:"level"`
	DebugEnabled    bool   `json:"debug_enabled"`
	PerfEnabled     bool   `json:"perf_enabled"`
	PerfVerbose     bool   `json:"perf_verbose"`
	SlowThresholdMS int64  `json:"slow_threshold_ms"`
}

type loggingSettingsRequest struct {
	Level           *string `json:"level"`
	PerfEnabled     *bool   `json:"perf_enabled"`
	PerfVerbose     *bool   `json:"perf_verbose"`
	SlowThresholdMS *int64  `json:"slow_threshold_ms"`
}

func settingsToResponse(s common.LogSettings) loggingSettingsResponse {
	return loggingSettingsResponse{
		Level:           common.LevelString(s.Level),
		DebugEnabled:    s.Level <= slog.LevelDebug,
		PerfEnabled:     s.PerfEnabled,
		PerfVerbose:     s.PerfVerbose,
		SlowThresholdMS: s.SlowThresholdMS,
	}
}

// handleAdminLogging GET/PUT /api/v1/admin/logging — runtime log configuration.
func (s *Server) handleAdminLogging(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, settingsToResponse(common.GetLogSettings()))
	case http.MethodPut, http.MethodPatch:
		body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body failed")
			return
		}

		var req loggingSettingsRequest
		if len(body) > 0 {
			if err := json.Unmarshal(body, &req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON")
				return
			}
		}

		cur := common.GetLogSettings()
		if req.Level != nil {
			level, ok := common.ParseLevelString(*req.Level)
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid level (use debug|info|warn|error)")
				return
			}
			cur.Level = level
		}
		if req.PerfEnabled != nil {
			cur.PerfEnabled = *req.PerfEnabled
		}
		if req.PerfVerbose != nil {
			cur.PerfVerbose = *req.PerfVerbose
		}
		if req.SlowThresholdMS != nil {
			if *req.SlowThresholdMS < 0 {
				writeError(w, http.StatusBadRequest, "slow_threshold_ms must be >= 0")
				return
			}
			cur.SlowThresholdMS = *req.SlowThresholdMS
		}

		common.ApplyLogSettings(cur)
		s.logger.Info("logging settings updated",
			"level", common.LevelString(cur.Level),
			"perf_enabled", cur.PerfEnabled,
			"perf_verbose", cur.PerfVerbose,
			"slow_threshold_ms", cur.SlowThresholdMS,
		)
		writeJSON(w, http.StatusOK, settingsToResponse(cur))
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
