package application

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	domain "github.com/EEG-DB/eegdb-storage"
)

const (
	AdminJobStatusPending   AdminJobStatus = "pending"
	AdminJobStatusRunning   AdminJobStatus = "running"
	AdminJobStatusCompleted AdminJobStatus = "completed"
	AdminJobStatusFailed    AdminJobStatus = "failed"
	AdminJobStatusCanceled  AdminJobStatus = "canceled"
	defaultAdminJobWorkers                 = 2
	defaultAdminJobHistory                 = 1000
)

type AdminJobStatus string
type AdminJobType string

const (
	AdminJobTypeCheck       AdminJobType = "check"
	AdminJobTypeQualityScan AdminJobType = "quality_scan"
)

type AdminJobParams struct {
	Quick           *bool                          `json:"quick,omitempty"`
	StudyID         string                         `json:"study_id,omitempty"`
	DetectorOptions *domain.QualityDetectorOptions `json:"detector_options,omitempty"`
}

type AdminJobResult struct {
	Check       *domain.IntegrityCheckResult `json:"check,omitempty"`
	QualityScan *domain.QualityScanReport    `json:"quality_scan,omitempty"`
}

// AdminJob describes one asynchronous administrative operation.
type AdminJob struct {
	ID         string          `json:"job_id"`
	Type       AdminJobType    `json:"type"`
	Status     AdminJobStatus  `json:"status"`
	Progress   float64         `json:"progress"`
	Params     AdminJobParams  `json:"params"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	Result     *AdminJobResult `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`

	cancel   context.CancelFunc
	sequence uint64
}

// AdminJobOperations is the application subset used by background admin jobs.
type AdminJobOperations interface {
	CheckWithOptions(ctx context.Context, opts domain.IntegrityCheckOptions) (*domain.IntegrityCheckResult, error)
	ScanQuality(ctx context.Context, studyID string, opts domain.QualityDetectorOptions) (domain.QualityScanReport, error)
}

// AdminJobController is the transport-facing lifecycle for asynchronous
// administrative work. Shutdown remains owned by the bootstrap registry.
type AdminJobController interface {
	SubmitCheck(quick bool) *AdminJob
	SubmitQualityScan(studyID string, opts domain.QualityDetectorOptions) *AdminJob
	Get(id string) (*AdminJob, bool)
	List() []*AdminJob
	Cancel(id string) (*AdminJob, bool)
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
	return s.submit(AdminJobTypeCheck, AdminJobParams{Quick: &quick}, func(ctx context.Context) (AdminJobResult, error) {
		result, err := s.operations.CheckWithOptions(ctx, domain.IntegrityCheckOptions{Quick: quick})
		return AdminJobResult{Check: result}, err
	})
}

func (s *AdminJobService) SubmitQualityScan(studyID string, opts domain.QualityDetectorOptions) *AdminJob {
	normalized := opts.Normalize()
	return s.submit(AdminJobTypeQualityScan, AdminJobParams{
		StudyID: studyID, DetectorOptions: &normalized,
	}, func(ctx context.Context) (AdminJobResult, error) {
		report, err := s.operations.ScanQuality(ctx, studyID, normalized)
		return AdminJobResult{QualityScan: &report}, err
	})
}

func (s *AdminJobService) submit(jobType AdminJobType, params AdminJobParams, task func(context.Context) (AdminJobResult, error)) *AdminJob {
	ctx, cancel := context.WithCancel(context.Background())
	sequence := s.seq.Add(1)
	job := &AdminJob{
		ID:        fmt.Sprintf("%s-%d", jobType, sequence),
		sequence:  sequence,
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

func (s *AdminJobService) run(id string, ctx context.Context, task func(context.Context) (AdminJobResult, error)) {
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
		job.Result = &result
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
		return adminJobBefore(out[i], out[j])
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

// Multiple submissions can fall on one tick of the system clock. Do not let
// map iteration order decide which completed job to evict.
func adminJobBefore(a, b *AdminJob) bool {
	if a.CreatedAt.Equal(b.CreatedAt) {
		return a.sequence < b.sequence
	}
	return a.CreatedAt.Before(b.CreatedAt)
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
		return adminJobBefore(terminal[i], terminal[j])
	})
	remove := len(s.jobs) - s.maxHistory + 1
	for i := 0; i < remove && i < len(terminal); i++ {
		delete(s.jobs, terminal[i].ID)
	}
}

func isTerminalAdminJobStatus(status AdminJobStatus) bool {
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
	if job.Params.Quick != nil {
		quick := *job.Params.Quick
		copy.Params.Quick = &quick
	}
	if job.Params.DetectorOptions != nil {
		options := *job.Params.DetectorOptions
		copy.Params.DetectorOptions = &options
	}
	if job.Result != nil {
		result := *job.Result
		copy.Result = &result
	}
	return &copy
}
