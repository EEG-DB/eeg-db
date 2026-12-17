package application

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type adminJobOperationsStub struct {
	check func(context.Context, domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error)
	scan  func(context.Context, string, domain.QualityDetectorOptions) (domain.QualityScanReport, error)
}

func (s adminJobOperationsStub) CheckWithOptions(ctx context.Context, opts domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
	return s.check(ctx, opts)
}

func (s adminJobOperationsStub) ScanQuality(ctx context.Context, studyID string, opts domain.QualityDetectorOptions) (domain.QualityScanReport, error) {
	return s.scan(ctx, studyID, opts)
}

func TestAdminJobServiceCompletesCheck(t *testing.T) {
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(_ context.Context, opts domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
			assert.True(t, opts.Quick)
			return &domain.IntegrityCheckResult{OK: true}, nil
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
	require.NotNil(t, job.Result)
	assert.Equal(t, &domain.IntegrityCheckResult{OK: true}, job.Result.Check)
}

func TestAdminJobServiceCancelsRunningWork(t *testing.T) {
	started := make(chan struct{})
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(ctx context.Context, _ domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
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
		check: func(context.Context, domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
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

func TestAdminJobServiceBoundsConcurrentWork(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, defaultAdminJobWorkers+1)
	var running atomic.Int32
	var maximum atomic.Int32
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(context.Context, domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
			current := running.Add(1)
			defer running.Add(-1)
			for {
				observed := maximum.Load()
				if current <= observed || maximum.CompareAndSwap(observed, current) {
					break
				}
			}
			started <- struct{}{}
			<-release
			return &domain.IntegrityCheckResult{OK: true}, nil
		},
		scan: unexpectedQualityScan(t),
	})
	t.Cleanup(service.Close)

	for range defaultAdminJobWorkers + 1 {
		service.SubmitCheck(false)
	}
	for range defaultAdminJobWorkers {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("worker did not start")
		}
	}
	select {
	case <-started:
		t.Fatal("more workers started than allowed")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)

	require.Eventually(t, func() bool {
		return len(service.List()) == defaultAdminJobWorkers+1 &&
			service.List()[defaultAdminJobWorkers].Status == AdminJobStatusCompleted
	}, time.Second, time.Millisecond)
	assert.Equal(t, int32(defaultAdminJobWorkers), maximum.Load())
}

func TestAdminJobServiceCloseWaitsForCanceledWorker(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(ctx context.Context, _ domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
			close(started)
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		},
		scan: unexpectedQualityScan(t),
	})
	service.SubmitCheck(false)
	<-started

	require.NoError(t, service.CloseContext(context.Background()))
	select {
	case <-stopped:
	default:
		t.Fatal("close returned before the worker stopped")
	}
}

func TestTiedAdminJobTimestampsUseSubmissionSequence(t *testing.T) {
	service := NewAdminJobService(nil)
	t.Cleanup(service.Close)
	service.maxHistory = 2
	now := time.Now().UTC()
	older := &AdminJob{ID: "scan-9", CreatedAt: now, Status: AdminJobStatusCompleted, sequence: 9}
	newer := &AdminJob{ID: "check-10", CreatedAt: now, Status: AdminJobStatusCompleted, sequence: 10}
	service.jobs[older.ID] = older
	service.jobs[newer.ID] = newer
	require.True(t, adminJobBefore(older, newer))
	require.Equal(t, older.ID, service.List()[0].ID)
	service.mu.Lock()
	service.pruneTerminalJobsLocked()
	service.mu.Unlock()
	_, found := service.Get(older.ID)
	require.False(t, found)
}

func TestAdminJobServicePrunesOldTerminalJobs(t *testing.T) {
	service := NewAdminJobService(adminJobOperationsStub{
		check: func(context.Context, domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error) {
			return &domain.IntegrityCheckResult{OK: true}, nil
		},
		scan: unexpectedQualityScan(t),
	})
	service.maxHistory = 2
	t.Cleanup(service.Close)

	first := service.SubmitCheck(false)
	require.Eventually(t, func() bool {
		job, ok := service.Get(first.ID)
		return ok && job.Status == AdminJobStatusCompleted
	}, time.Second, time.Millisecond)
	second := service.SubmitCheck(false)
	require.Eventually(t, func() bool {
		job, ok := service.Get(second.ID)
		return ok && job.Status == AdminJobStatusCompleted
	}, time.Second, time.Millisecond)
	third := service.SubmitCheck(false)
	require.Eventually(t, func() bool {
		job, ok := service.Get(third.ID)
		return ok && job.Status == AdminJobStatusCompleted
	}, time.Second, time.Millisecond)

	_, found := service.Get(first.ID)
	assert.False(t, found)
	assert.Len(t, service.List(), 2)
}

func unexpectedQualityScan(t *testing.T) func(context.Context, string, domain.QualityDetectorOptions) (domain.QualityScanReport, error) {
	t.Helper()
	return func(context.Context, string, domain.QualityDetectorOptions) (domain.QualityScanReport, error) {
		t.Fatal("unexpected quality scan")
		return domain.QualityScanReport{}, nil
	}
}
