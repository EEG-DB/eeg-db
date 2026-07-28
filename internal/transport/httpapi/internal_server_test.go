package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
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
	database, err := db.Open(db.Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	server := NewHTTPServer(testHTTPServices(database), HTTPServerConfig{Port: 0}, nil)
	server.adminJobs = application.NewAdminJobService(blockingAdminJobOperations{})
	job := server.adminJobs.SubmitCheck(true)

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
	server := NewHTTPServer(testHTTPServices(database), HTTPServerConfig{Port: 0, MaxQueryConcurrent: 1}, nil)
	server.querySem <- struct{}{}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/studies/study/channels/0/data", nil)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, req)
	require.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "too many concurrent queries")
}

func testHTTPServices(database *db.Database) application.HTTPServices {
	return application.HTTPServices{
		StudyService:       database,
		ImportService:      database.Imports(),
		SignalReadService:  database,
		SignalWriteService: database,
		EventService:       database.Events(),
		QualityService:     database.Quality(),
		MaintenanceService: database.Maintenance(),
		RuntimeService:     database.Runtime(),
		AnalysisService:    application.NewAnalysisService(database.Events(), database),
		AuthService:        database.Runtime().Auth(),
	}
}
