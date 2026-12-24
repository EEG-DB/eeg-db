package httpapi_test

import (
	"net/http/httptest"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	httpapitest "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
)

type testServer = httpapitest.HTTPHarness

func setupTestServer(t *testing.T) (*testServer, string) {
	t.Helper()
	server := httpapitest.NewHTTPHarness(t, httpapi.HTTPServerConfig{})
	return server, server.DataDir
}

func setupTestServerWithConfig(t *testing.T, cfg httpapi.HTTPServerConfig) *testServer {
	t.Helper()
	return httpapitest.NewHTTPHarness(t, cfg)
}

func makeRequest(t *testing.T, server *testServer, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	return server.Request(t, method, path, body)
}

func postStudy(t *testing.T, server *testServer, body map[string]interface{}) domain.Study {
	t.Helper()
	return server.PostStudy(t, body)
}

func waitForAdminJob(t *testing.T, server *testServer, jobID string) map[string]interface{} {
	t.Helper()
	return server.WaitForAdminJob(t, jobID)
}

func makeIndices(n int) []uint64 {
	return httpapitest.Indices(n)
}
