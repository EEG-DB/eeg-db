package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/stretchr/testify/require"
)

func newObservabilityTestServer(t *testing.T, cfg HTTPServerConfig, accessLogger *slog.Logger) *HTTPServer {
	t.Helper()
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() {
		if serverOutput := database; serverOutput != nil {
			_ = serverOutput.Close()
		}
	})
	return NewHTTPServer(database, cfg, accessLogger)
}

func TestRequestIDIsGeneratedAndEchoed(t *testing.T) {
	server := newObservabilityTestServer(t, HTTPServerConfig{}, nil)

	rr := makeRequest(t, server, http.MethodGet, "/health", nil)
	require.NotEmpty(t, rr.Header().Get("X-Request-ID"))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("X-Request-ID", "client-request-42")
	rr = httptest.NewRecorder()
	server.httpServer.Handler.ServeHTTP(rr, req)
	require.Equal(t, "client-request-42", rr.Header().Get("X-Request-ID"))
}

func TestAccessLogCanUseSeparateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "access.log")
	logFiles, err := logging.NewManager(logging.Config{
		AccessEnabled: true,
		AccessPath:    path,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, logFiles.Close()) })
	server := newObservabilityTestServer(t, HTTPServerConfig{
		AccessLogEnabled: true,
	}, logFiles.AccessLogger("http.access"))

	rr := makeRequest(t, server, http.MethodGet, "/health", nil)
	require.Equal(t, http.StatusOK, rr.Code)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `msg="http access"`)
	require.Contains(t, string(data), "request_id=")
	require.Contains(t, string(data), "path=/health")
}

func TestPprofRoutesAreOptIn(t *testing.T) {
	disabled := newObservabilityTestServer(t, HTTPServerConfig{}, nil)
	rr := makeRequest(t, disabled, http.MethodGet, "/api/v1/admin/debug/pprof/goroutine?debug=1", nil)
	require.Equal(t, http.StatusNotFound, rr.Code)

	enabled := newObservabilityTestServer(t, HTTPServerConfig{PprofEnabled: true}, nil)
	rr = makeRequest(t, enabled, http.MethodGet, "/api/v1/admin/debug/pprof/goroutine?debug=1", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	require.Contains(t, rr.Body.String(), "goroutine profile")
}

func TestMetricsEndpointCanBeDisabled(t *testing.T) {
	server := newObservabilityTestServer(t, HTTPServerConfig{MetricsDisabled: true}, nil)
	rr := makeRequest(t, server, http.MethodGet, "/metrics", nil)
	require.Equal(t, http.StatusNotFound, rr.Code)
}
