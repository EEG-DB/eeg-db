// Package httpapitest provides reusable black-box HTTP test harnesses.
package httpapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	db "github.com/EEG-DB/eegdb-storage/pkg/storage"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/internal/bootstrap"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/pkg/logging"
	"github.com/EEG-DB/eeg-db/pkg/server"
	"github.com/stretchr/testify/require"
)

// HTTPHarness owns an isolated database and an in-memory HTTP server.
type HTTPHarness struct {
	Server     *HarnessServer
	Database   *db.Database
	DataDir    string
	AdminToken string
}

// HarnessServer exposes the production server through the default database
// route so integration tests can focus on endpoint behavior.
type HarnessServer struct {
	*httpapi.HTTPServer
}

// Handler returns the server handler with default-database paths applied.
func (s *HarnessServer) Handler() http.Handler {
	next := s.HTTPServer.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = defaultDatabasePath(r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// NewHTTPHarness creates an isolated HTTP integration-test environment.
func NewHTTPHarness(t testing.TB, cfg httpapi.HTTPServerConfig) *HTTPHarness {
	return NewHTTPHarnessWithAccessLogger(t, cfg, nil)
}

// NewHTTPHarnessWithAccessLogger creates a harness with an injected access logger.
func NewHTTPHarnessWithAccessLogger(t testing.TB, cfg httpapi.HTTPServerConfig, accessLogger *slog.Logger) *HTTPHarness {
	return newHTTPHarness(t, cfg, accessLogger, false)
}

// NewAuthenticatedHTTPHarness creates a harness with account authentication
// enabled and a pre-created global administrator.
func NewAuthenticatedHTTPHarness(t testing.TB, cfg httpapi.HTTPServerConfig) *HTTPHarness {
	return newHTTPHarness(t, cfg, nil, true)
}

func newHTTPHarness(t testing.TB, cfg httpapi.HTTPServerConfig, accessLogger *slog.Logger, authEnabled bool) *HTTPHarness {
	t.Helper()
	dataDir := t.TempDir()
	logFiles, err := logging.NewManager(logging.Config{
		AuditEnabled:    true,
		AuditPath:       filepath.Join(dataDir, "audit.log"),
		AuditMaxSizeMB:  100,
		AuditMaxBackups: 10,
	})
	require.NoError(t, err)

	databaseServer, err := server.OpenWithOptions(db.Options{
		DataDir:      dataDir,
		MemTableSize: 64 * 1024 * 1024,
		AuditLogger:  logFiles.AuditLogger(),
	}, server.ServerOptions{AuthEnabled: authEnabled, AuthTokenTTL: time.Minute, AuditLogger: logFiles.AuditLogger()})
	require.NoError(t, err)
	adminToken := ""
	if authEnabled {
		accounts, accountErr := databaseServer.AccountAuth()
		require.NoError(t, accountErr)
		_, accountErr = accounts.CreateUser(context.Background(), "test-admin", "test-admin-password", true)
		require.NoError(t, accountErr)
		adminToken, _, accountErr = accounts.Login(context.Background(), "test-admin", "test-admin-password")
		require.NoError(t, accountErr)
	}
	lease, err := databaseServer.AcquireDatabase("default")
	require.NoError(t, err)
	database := lease.Database

	httpServer := httpapi.NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), cfg, accessLogger)
	t.Cleanup(func() {
		lease.Release()
		require.NoError(t, databaseServer.Close())
		require.NoError(t, logFiles.Close())
	})
	return &HTTPHarness{
		Server:     &HarnessServer{HTTPServer: httpServer},
		Database:   database,
		DataDir:    dataDir,
		AdminToken: adminToken,
	}
}

// Request sends one JSON request through the complete HTTP middleware stack.
func (h *HTTPHarness) Request(t testing.TB, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	path = defaultDatabasePath(path)
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		bodyReader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, bodyReader)
	if h.AdminToken != "" {
		req.Header.Set("Authorization", "Bearer "+h.AdminToken)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	h.Server.Handler().ServeHTTP(recorder, req)
	return recorder
}

func defaultDatabasePath(path string) string {
	if strings.HasPrefix(path, "/api/v1/databases/") {
		return path
	}
	if strings.HasPrefix(path, "/api/v1/process/") {
		return path
	}
	if strings.HasPrefix(path, "/api/v1/") {
		return "/api/v1/databases/default" + strings.TrimPrefix(path, "/api/v1")
	}
	return path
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
