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
	"github.com/eegdb/eegdb-storage/pkg/db"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/maintenance"
	"github.com/eegdb/eegdb-storage/pkg/quality"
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

type adminJobResolver struct {
	application.DatabaseServiceResolver
	jobs *application.AdminJobService
}

func (r adminJobResolver) AcquireHTTP(databaseID string) (application.HTTPServiceLease, error) {
	lease, err := r.DatabaseServiceResolver.AcquireHTTP(databaseID)
	if err == nil {
		lease.AdminJobs = r.jobs
	}
	return lease, err
}

func TestAdminJobsCanCancelPendingJob(t *testing.T) {
	databaseServer, err := dbserver.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, databaseServer.Close()) })
	resolver := bootstrap.NewDatabaseServiceResolver(databaseServer)
	t.Cleanup(func() { require.NoError(t, resolver.Close()) })
	jobs := application.NewAdminJobService(blockingAdminJobOperations{})
	t.Cleanup(jobs.Close)
	server := NewHTTPServer(adminJobResolver{DatabaseServiceResolver: resolver, jobs: jobs}, HTTPServerConfig{Port: 0}, nil)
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
	resolver := bootstrap.NewDatabaseServiceResolver(databaseServer)
	t.Cleanup(func() { require.NoError(t, resolver.Close()) })

	lease, err := resolver.AcquireHTTP("jobs")
	require.NoError(t, err)
	jobs := lease.AdminJobs
	lease.Release()
	job := jobs.SubmitCheck(true)
	require.Eventually(t, func() bool {
		current, ok := jobs.Get(job.ID)
		return ok && (current.Status == application.AdminJobStatusCompleted || current.Status == application.AdminJobStatusFailed)
	}, 2*time.Second, 10*time.Millisecond)

	require.NoError(t, databaseServer.DeleteDatabase("jobs"))
	assert.Equal(t, application.AdminJobStatusCanceled, jobs.SubmitCheck(true).Status)

	require.NoError(t, databaseServer.CreateDatabase("jobs"))
	recreatedLease, err := resolver.AcquireHTTP("jobs")
	require.NoError(t, err)
	recreated := recreatedLease.AdminJobs
	recreatedLease.Release()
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
