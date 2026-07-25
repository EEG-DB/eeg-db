package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminJobsCanCancelPendingJob(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	server := NewHTTPServer(database, HTTPServerConfig{Port: 0}, nil)
	job, _ := server.adminJobs.create("check", map[string]interface{}{"quick": true})

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/jobs/"+job.ID, nil)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response map[string]interface{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, "canceled", response["status"])
}

func TestAPIQueryRejectsWhenConcurrencyLimitReached(t *testing.T) {
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	server := NewHTTPServer(database, HTTPServerConfig{Port: 0, MaxQueryConcurrent: 1}, nil)
	server.querySem <- struct{}{}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/studies/study/channels/0/data", nil)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, req)
	require.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "too many concurrent queries")
}
