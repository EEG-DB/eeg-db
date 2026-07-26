package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type adminJobOperationsStub struct {
	check func(context.Context, maintenance.CheckOptions) (*maintenance.CheckResult, error)
	scan  func(context.Context, string, quality.DetectorOptions) (domain.QualityScanReport, error)
}

func (s adminJobOperationsStub) CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error) {
	return s.check(ctx, opts)
}

func (s adminJobOperationsStub) ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error) {
	return s.scan(ctx, studyID, opts)
}

func TestAdminJobServiceCompletesCheck(t *testing.T) {
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(_ context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error) {
			assert.True(t, opts.Quick)
			return &maintenance.CheckResult{OK: true}, nil
		},
		scan: unexpectedQualityScan(t),
	})

	submitted := service.SubmitCheck(true)
	require.Equal(t, AdminJobStatusPending, submitted.Status)
	require.Eventually(t, func() bool {
		job, ok := service.Get(submitted.ID)
		return ok && job.Status == AdminJobStatusCompleted
	}, time.Second, time.Millisecond)

	job, ok := service.Get(submitted.ID)
	require.True(t, ok)
	assert.Equal(t, float64(1), job.Progress)
	assert.Equal(t, &maintenance.CheckResult{OK: true}, job.Result)
}

func TestAdminJobServiceCancelsRunningWork(t *testing.T) {
	started := make(chan struct{})
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(ctx context.Context, _ maintenance.CheckOptions) (*maintenance.CheckResult, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		},
		scan: unexpectedQualityScan(t),
	})

	submitted := service.SubmitCheck(false)
	<-started
	canceled, ok := service.Cancel(submitted.ID)
	require.True(t, ok)
	assert.Equal(t, AdminJobStatusCanceled, canceled.Status)

	require.Eventually(t, func() bool {
		job, found := service.Get(submitted.ID)
		return found && job.Status == AdminJobStatusCanceled
	}, time.Second, time.Millisecond)
}

func TestAdminJobServiceReportsFailureAndCloses(t *testing.T) {
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(context.Context, maintenance.CheckOptions) (*maintenance.CheckResult, error) {
			return nil, errors.New("check failed")
		},
		scan: unexpectedQualityScan(t),
	})

	submitted := service.SubmitCheck(false)
	require.Eventually(t, func() bool {
		job, ok := service.Get(submitted.ID)
		return ok && job.Status == AdminJobStatusFailed
	}, time.Second, time.Millisecond)
	service.Close()

	rejected := service.SubmitCheck(false)
	assert.Equal(t, AdminJobStatusCanceled, rejected.Status)
	assert.Equal(t, "job service closed", rejected.Error)
	_, stored := service.Get(rejected.ID)
	assert.False(t, stored)
}

func unexpectedQualityScan(t *testing.T) func(context.Context, string, quality.DetectorOptions) (domain.QualityScanReport, error) {
	t.Helper()
	return func(context.Context, string, quality.DetectorOptions) (domain.QualityScanReport, error) {
		t.Fatal("unexpected quality scan")
		return domain.QualityScanReport{}, nil
	}
}
