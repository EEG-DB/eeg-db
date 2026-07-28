package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/eegdb/eegdb/pkg/logging"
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

func settingsToResponse(s logging.LogSettings) loggingSettingsResponse {
	return loggingSettingsResponse{
		Level:           logging.LevelString(s.Level),
		DebugEnabled:    s.Level <= slog.LevelDebug,
		PerfEnabled:     s.PerfEnabled,
		PerfVerbose:     s.PerfVerbose,
		SlowThresholdMS: s.SlowThresholdMS,
	}
}

// getAdminLogging godoc
// @Summary      Get runtime logging settings
// @Description  Return the active log level and performance-log settings
// @Tags         admin
// @Produce      json
// @Success      200  {object}  loggingSettingsResponse
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/logging [get]
func (s *databaseScope) getAdminLogging(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, settingsToResponse(logging.GetLogSettings()))
}

// updateAdminLogging godoc
// @Summary      Update runtime logging settings
// @Description  Replace or partially update log level and performance-log settings
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        settings  body  loggingSettingsRequest  true  "Logging settings"
// @Success      200  {object}  loggingSettingsResponse
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/logging [put]
// @Router       /api/v1/databases/{databaseID}/admin/logging [patch]
func (s *databaseScope) updateAdminLogging(w http.ResponseWriter, r *http.Request) {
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

	cur := logging.GetLogSettings()
	if req.Level != nil {
		level, ok := logging.ParseLevelString(*req.Level)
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

	logging.ApplyLogSettings(cur)
	s.logger.Info("logging settings updated",
		"level", logging.LevelString(cur.Level),
		"perf_enabled", cur.PerfEnabled,
		"perf_verbose", cur.PerfVerbose,
		"slow_threshold_ms", cur.SlowThresholdMS,
	)
	writeJSON(w, http.StatusOK, settingsToResponse(cur))
}
