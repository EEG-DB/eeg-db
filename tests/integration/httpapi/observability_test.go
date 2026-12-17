package httpapi_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	httpapitest "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/stretchr/testify/require"
)

func newObservabilityTestServer(t *testing.T, cfg httpapi.HTTPServerConfig, accessLogger *slog.Logger) *httpapitest.HTTPHarness {
	t.Helper()
	return httpapitest.NewHTTPHarnessWithAccessLogger(t, cfg, accessLogger)
}

func TestRequestIDIsGeneratedAndEchoed(t *testing.T) {
	server := newObservabilityTestServer(t, httpapi.HTTPServerConfig{}, nil)

	rr := performRequest(server, http.MethodGet, "/health")
	require.NotEmpty(t, rr.Header().Get("X-Request-ID"))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("X-Request-ID", "client-request-42")
	rr = httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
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
	server := newObservabilityTestServer(t, httpapi.HTTPServerConfig{
		AccessLogEnabled: true,
	}, logFiles.AccessLogger("http.access"))

	rr := performRequest(server, http.MethodGet, "/health")
	require.Equal(t, http.StatusOK, rr.Code)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `msg="http access"`)
	require.Contains(t, string(data), "request_id=")
	require.Contains(t, string(data), "path=/health")
}

func TestPprofRoutesAreOptIn(t *testing.T) {
	disabled := newObservabilityTestServer(t, httpapi.HTTPServerConfig{}, nil)
	rr := performRequest(disabled, http.MethodGet, "/api/v1/process/admin/debug/pprof/goroutine?debug=1")
	require.Equal(t, http.StatusNotFound, rr.Code)

	enabled := httpapitest.NewAuthenticatedHTTPHarness(t, httpapi.HTTPServerConfig{PprofEnabled: true})
	rr = performRequest(enabled, http.MethodGet, "/api/v1/process/admin/debug/pprof/goroutine?debug=1")
	require.Equal(t, http.StatusOK, rr.Code)
	require.Contains(t, rr.Body.String(), "goroutine profile")
}

func TestMetricsEndpointCanBeDisabled(t *testing.T) {
	server := newObservabilityTestServer(t, httpapi.HTTPServerConfig{MetricsDisabled: true}, nil)
	rr := performRequest(server, http.MethodGet, "/metrics")
	require.Equal(t, http.StatusNotFound, rr.Code)
}

func performRequest(server *httpapitest.HTTPHarness, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if server.AdminToken != "" {
		req.Header.Set("Authorization", "Bearer "+server.AdminToken)
	}
	recorder := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(recorder, req)
	return recorder
}
