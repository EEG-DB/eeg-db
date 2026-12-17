package httpapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	httpapitest "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminLoggingGETPUT(t *testing.T) {
	logging.Init(logging.LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	logging.ApplyLogSettings(logging.DefaultLogSettings())

	srv := httpapitest.NewAuthenticatedHTTPHarness(t, httpapi.HTTPServerConfig{Port: 0})

	t.Run("GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/process/admin/logging", nil)
		req.Header.Set("Authorization", "Bearer "+srv.AdminToken)
		w := httptest.NewRecorder()
		srv.Server.Handler().ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)

		var resp struct {
			Level string `json:"level"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "info", resp.Level)
	})

	t.Run("PUT enable debug and perf", func(t *testing.T) {
		body := `{"level":"debug","perf_enabled":true,"perf_verbose":true,"slow_threshold_ms":50}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/process/admin/logging", bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+srv.AdminToken)
		w := httptest.NewRecorder()
		srv.Server.Handler().ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)

		s := logging.GetLogSettings()
		assert.True(t, logging.DebugEnabled())
		assert.True(t, logging.PerfVerbose())
		assert.Equal(t, int64(50), s.SlowThresholdMS)
	})
}
