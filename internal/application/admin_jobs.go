package application

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
)

const (
	AdminJobStatusPending   = "pending"
	AdminJobStatusRunning   = "running"
	AdminJobStatusCompleted = "completed"
	AdminJobStatusFailed    = "failed"
	AdminJobStatusCanceled  = "canceled"
	defaultAdminJobWorkers  = 2
	defaultAdminJobHistory  = 1000
)

// AdminJob describes one asynchronous administrative operation.
type AdminJob struct {
	ID         string                 `json:"job_id"`
	Type       string                 `json:"type"`
	Status     string                 `json:"status"`
	Progress   float64                `json:"progress"`
	Params     map[string]interface{} `json:"params,omitempty"`
	CreatedAt  time.Time              `json:"created_at"`
	StartedAt  *time.Time             `json:"started_at,omitempty"`
	FinishedAt *time.Time             `json:"finished_at,omitempty"`
	Result     interface{}            `json:"result,omitempty"`
	Error      string                 `json:"error,omitempty"`

	cancel context.CancelFunc
}

// AdminJobOperations is the application subset used by background admin jobs.
type AdminJobOperations interface {
	CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error)
	ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error)
}

// AdminJobService owns the lifecycle of asynchronous administrative work.
type AdminJobService struct {
	operations AdminJobOperations

	mu         sync.RWMutex
	seq        atomic.Uint64
	jobs       map[string]*AdminJob
	closed     bool
	slots      chan struct{}
	wg         sync.WaitGroup
	closeOnce  sync.Once
	closeDone  chan struct{}
	maxHistory int
}

func NewAdminJobService(operations AdminJobOperations) *AdminJobService {
	return &AdminJobService{
		operations: operations,
		jobs:       make(map[string]*AdminJob),
		slots:      make(chan struct{}, defaultAdminJobWorkers),
		closeDone:  make(chan struct{}),
		maxHistory: defaultAdminJobHistory,
	}
}

func (s *AdminJobService) SubmitCheck(quick bool) *AdminJob {
	return s.submit("check", map[string]interface{}{"quick": quick}, func(ctx context.Context) (interface{}, error) {
		return s.operations.CheckWithOptions(ctx, maintenance.CheckOptions{Quick: quick})
	})
}

func (s *AdminJobService) SubmitQualityScan(studyID string, opts quality.DetectorOptions) *AdminJob {
	normalized := opts.Normalize()
	return s.submit("quality_scan", map[string]interface{}{
		"study_id":         studyID,
		"detector_options": normalized,
	}, func(ctx context.Context) (interface{}, error) {
		return s.operations.ScanQuality(ctx, studyID, normalized)
	})
}

func (s *AdminJobService) submit(jobType string, params map[string]interface{}, task func(context.Context) (interface{}, error)) *AdminJob {
	ctx, cancel := context.WithCancel(context.Background())
	job := &AdminJob{
		ID:        fmt.Sprintf("%s-%d", jobType, s.seq.Add(1)),
		Type:      jobType,
		Status:    AdminJobStatusPending,
		Params:    params,
		CreatedAt: time.Now().UTC(),
		cancel:    cancel,
	}

	s.mu.Lock()
	start := false
	if s.closed {
		now := time.Now().UTC()
		job.Status = AdminJobStatusCanceled
		job.Progress = 1
		job.FinishedAt = &now
		job.Error = "job service closed"
		cancel()
	} else {
		s.pruneTerminalJobsLocked()
		s.jobs[job.ID] = job
		s.wg.Add(1)
		start = true
	}
	submitted := cloneAdminJob(job)
	s.mu.Unlock()

	if start {
		go s.run(job.ID, ctx, task)
	}
	return submitted
}

func (s *AdminJobService) run(id string, ctx context.Context, task func(context.Context) (interface{}, error)) {
	defer s.wg.Done()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return
	}
	started := time.Now().UTC()
	s.mu.Lock()
	job, ok := s.jobs[id]
	if !ok || job.Status == AdminJobStatusCanceled {
		s.mu.Unlock()
		return
	}
	job.Status = AdminJobStatusRunning
	job.StartedAt = &started
	s.mu.Unlock()

	result, err := task(ctx)
	finished := time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok = s.jobs[id]
	if !ok || job.Status == AdminJobStatusCanceled {
		return
	}
	job.FinishedAt = &finished
	job.Progress = 1
	switch {
	case ctx.Err() == context.Canceled:
		job.Status = AdminJobStatusCanceled
		job.Error = "job canceled"
	case err != nil:
		job.Status = AdminJobStatusFailed
		job.Error = err.Error()
	default:
		job.Status = AdminJobStatusCompleted
		job.Result = result
	}
}

func (s *AdminJobService) Get(id string) (*AdminJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	return cloneAdminJob(job), true
}

func (s *AdminJobService) List() []*AdminJob {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*AdminJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		out = append(out, cloneAdminJob(job))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (s *AdminJobService) Cancel(id string) (*AdminJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	if !isTerminalAdminJobStatus(job.Status) {
		if job.cancel != nil {
			job.cancel()
		}
		now := time.Now().UTC()
		job.Status = AdminJobStatusCanceled
		job.FinishedAt = &now
		job.Progress = 1
		job.Error = "job canceled"
	}
	return cloneAdminJob(job), true
}

// Close prevents new jobs, cancels active work, and waits for workers.
func (s *AdminJobService) Close() {
	_ = s.CloseContext(context.Background())
}

// CloseContext waits for workers to observe cancellation or for ctx to expire.
func (s *AdminJobService) CloseContext(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		for _, job := range s.jobs {
			if isTerminalAdminJobStatus(job.Status) {
				continue
			}
			if job.cancel != nil {
				job.cancel()
			}
			now := time.Now().UTC()
			job.Status = AdminJobStatusCanceled
			job.FinishedAt = &now
			job.Progress = 1
			job.Error = "job service closed"
		}
		s.mu.Unlock()
		go func() {
			s.wg.Wait()
			close(s.closeDone)
		}()
	})
	select {
	case <-s.closeDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *AdminJobService) pruneTerminalJobsLocked() {
	if s.maxHistory <= 0 || len(s.jobs) < s.maxHistory {
		return
	}
	terminal := make([]*AdminJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		if isTerminalAdminJobStatus(job.Status) {
			terminal = append(terminal, job)
		}
	}
	sort.Slice(terminal, func(i, j int) bool {
		return terminal[i].CreatedAt.Before(terminal[j].CreatedAt)
	})
	remove := len(s.jobs) - s.maxHistory + 1
	for i := 0; i < remove && i < len(terminal); i++ {
		delete(s.jobs, terminal[i].ID)
	}
}

func isTerminalAdminJobStatus(status string) bool {
	switch status {
	case AdminJobStatusCompleted, AdminJobStatusFailed, AdminJobStatusCanceled:
		return true
	default:
		return false
	}
}

func cloneAdminJob(job *AdminJob) *AdminJob {
	copy := *job
	copy.cancel = nil
	if job.Params != nil {
		copy.Params = make(map[string]interface{}, len(job.Params))
		for key, value := range job.Params {
			copy.Params[key] = value
		}
	}
	return &copy
}
