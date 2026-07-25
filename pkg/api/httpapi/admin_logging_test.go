package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminLoggingGETPUT(t *testing.T) {
	common.Init(common.LogConfig{Level: slog.LevelInfo, Output: os.Stderr})
	common.ApplyLogSettings(common.DefaultLogSettings())

	d, err := db.Open(db.Options{DataDir: t.TempDir(), FlushInterval: 0})
	require.NoError(t, err)
	defer d.Close()

	srv := NewHTTPServer(d, HTTPServerConfig{Port: 0}, nil)

	t.Run("GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/logging", nil)
		w := httptest.NewRecorder()
		srv.httpServer.Handler.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)

		var resp loggingSettingsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "info", resp.Level)
	})

	t.Run("PUT enable debug and perf", func(t *testing.T) {
		body := `{"level":"debug","perf_enabled":true,"perf_verbose":true,"slow_threshold_ms":50}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/logging", bytes.NewReader([]byte(body)))
		w := httptest.NewRecorder()
		srv.httpServer.Handler.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)

		s := common.GetLogSettings()
		assert.True(t, common.DebugEnabled())
		assert.True(t, common.PerfVerbose())
		assert.Equal(t, int64(50), s.SlowThresholdMS)
	})
}
