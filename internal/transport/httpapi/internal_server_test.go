package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
	dbserver "github.com/eegdb/eegdb/pkg/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type blockingAdminJobOperations struct{}

func (blockingAdminJobOperations) CheckWithOptions(ctx context.Context, _ maintenance.CheckOptions) (*maintenance.CheckResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blockingAdminJobOperations) ScanQuality(ctx context.Context, _ string, _ quality.DetectorOptions) (domain.QualityScanReport, error) {
	<-ctx.Done()
	return domain.QualityScanReport{}, ctx.Err()
}

func TestAdminJobsCanCancelPendingJob(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{Port: 0}, nil)
	jobs := application.NewAdminJobService(blockingAdminJobOperations{})
	server.databaseJobs.jobs["default"] = jobs
	job := jobs.SubmitCheck(true)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/databases/default/admin/jobs/"+job.ID, nil)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response map[string]interface{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, "canceled", response["status"])
}

func TestAdminJobsAreRemovedWithDatabaseLifecycle(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	require.NoError(t, databaseServer.CreateDatabase("jobs"))
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{Port: 0}, nil)
	t.Cleanup(func() { require.NoError(t, server.Stop()) })

	jobs, err := server.adminJobsForDatabase("jobs")
	require.NoError(t, err)
	job := jobs.SubmitCheck(true)
	require.Eventually(t, func() bool {
		current, ok := jobs.Get(job.ID)
		return ok && (current.Status == application.AdminJobStatusCompleted || current.Status == application.AdminJobStatusFailed)
	}, 2*time.Second, 10*time.Millisecond)

	require.NoError(t, databaseServer.DeleteDatabase("jobs"))
	server.databaseJobs.mu.RLock()
	_, retained := server.databaseJobs.jobs["jobs"]
	server.databaseJobs.mu.RUnlock()
	assert.False(t, retained)
	assert.Equal(t, application.AdminJobStatusCanceled, jobs.SubmitCheck(true).Status)

	require.NoError(t, databaseServer.CreateDatabase("jobs"))
	recreated, err := server.adminJobsForDatabase("jobs")
	require.NoError(t, err)
	assert.NotSame(t, jobs, recreated)
	assert.Empty(t, recreated.List())
}

func TestAPIQueryRejectsWhenConcurrencyLimitReached(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	server := NewHTTPServer(bootstrap.NewDatabaseServiceResolver(databaseServer), HTTPServerConfig{Port: 0, MaxQueryConcurrent: 1}, nil)
	server.querySem <- struct{}{}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/databases/default/studies/study/channels/0/data", nil)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, req)
	require.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "too many concurrent queries")
}

func testHTTPServices(database *db.Database) application.HTTPServices {
	return bootstrap.HTTPServices(database)
}
