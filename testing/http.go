// Package eegdbtest provides reusable black-box test harnesses for EEGDB.
package eegdbtest

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/transport/httpapi"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/stretchr/testify/require"
)

// HTTPHarness owns an isolated database and an in-memory HTTP server.
type HTTPHarness struct {
	Server   *httpapi.HTTPServer
	Database *db.DB
	DataDir  string
}

// NewHTTPHarness creates an isolated HTTP integration-test environment.
func NewHTTPHarness(t testing.TB, cfg httpapi.HTTPServerConfig) *HTTPHarness {
	return NewHTTPHarnessWithAccessLogger(t, cfg, nil)
}

// NewHTTPHarnessWithAccessLogger creates a harness with an injected access logger.
func NewHTTPHarnessWithAccessLogger(t testing.TB, cfg httpapi.HTTPServerConfig, accessLogger *slog.Logger) *HTTPHarness {
	t.Helper()
	dataDir := t.TempDir()
	logFiles, err := logging.NewManager(logging.Config{
		AuditEnabled:    true,
		AuditPath:       filepath.Join(dataDir, "audit.log"),
		AuditMaxSizeMB:  100,
		AuditMaxBackups: 10,
	})
	require.NoError(t, err)

	database, err := db.Open(db.Options{
		DataDir:      dataDir,
		MemTableSize: 64 * 1024 * 1024,
		AuditLogger:  logFiles.AuditLogger(),
	})
	require.NoError(t, err)

	server := httpapi.NewHTTPServer(application.HTTPServices{
		StudyService:       database,
		SignalReadService:  database,
		SignalWriteService: database,
		EventService:       database,
		QualityService:     database,
		MaintenanceService: database,
		RuntimeService:     database.Runtime(),
		AnalysisService:    application.NewAnalysisService(database, database),
		AuthService:        database.Runtime().Auth(),
	}, cfg, accessLogger)
	t.Cleanup(func() {
		require.NoError(t, database.Close())
		require.NoError(t, logFiles.Close())
	})
	return &HTTPHarness{
		Server:   server,
		Database: database,
		DataDir:  dataDir,
	}
}

// Request sends one JSON request through the complete HTTP middleware stack.
func (h *HTTPHarness) Request(t testing.TB, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		bodyReader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, bodyReader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	h.Server.Handler().ServeHTTP(recorder, req)
	return recorder
}

// PostStudy creates a study through the public HTTP API.
func (h *HTTPHarness) PostStudy(t testing.TB, body map[string]interface{}) domain.Study {
	t.Helper()
	recorder := h.Request(t, http.MethodPost, "/api/v1/studies", body)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	var study domain.Study
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &study))
	require.NotEmpty(t, study.StudyID)
	return study
}

// WaitForAdminJob waits until an asynchronous admin job reaches a terminal state.
func (h *HTTPHarness) WaitForAdminJob(t testing.TB, jobID string) map[string]interface{} {
	t.Helper()
	var result map[string]interface{}
	for attempt := 0; attempt < 20; attempt++ {
		recorder := h.Request(t, http.MethodGet, "/api/v1/admin/jobs/"+jobID, nil)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
		switch result["status"] {
		case "completed", "failed", "canceled":
			return result
		}
		time.Sleep(10 * time.Millisecond)
	}
	return result
}

// Indices returns the sequence [0,n).
func Indices(n int) []uint64 {
	indices := make([]uint64, n)
	for index := range indices {
		indices[index] = uint64(index)
	}
	return indices
}
