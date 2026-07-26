package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb/pkg/quality"
)

const (
	adminJobStatusPending   = "pending"
	adminJobStatusRunning   = "running"
	adminJobStatusCompleted = "completed"
	adminJobStatusFailed    = "failed"
	adminJobStatusCanceled  = "canceled"
)

type adminJob struct {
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

type adminJobStore struct {
	mu   sync.RWMutex
	seq  atomic.Uint64
	jobs map[string]*adminJob
}

func newAdminJobStore() *adminJobStore {
	return &adminJobStore{jobs: make(map[string]*adminJob)}
}

func (s *adminJobStore) create(jobType string, params map[string]interface{}) (*adminJob, context.Context) {
	id := fmt.Sprintf("%s-%d", jobType, s.seq.Add(1))
	ctx, cancel := context.WithCancel(context.Background())
	job := &adminJob{
		ID:        id,
		Type:      jobType,
		Status:    adminJobStatusPending,
		Params:    params,
		CreatedAt: time.Now().UTC(),
		cancel:    cancel,
	}
	s.mu.Lock()
	s.jobs[id] = job
	s.mu.Unlock()
	return cloneAdminJob(job), ctx
}

func (s *adminJobStore) run(id string, ctx context.Context, fn func(context.Context) (interface{}, error)) {
	started := time.Now().UTC()
	s.mu.Lock()
	if job, ok := s.jobs[id]; ok {
		job.Status = adminJobStatusRunning
		job.StartedAt = &started
	}
	s.mu.Unlock()

	result, err := fn(ctx)
	finished := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return
	}
	job.FinishedAt = &finished
	job.Progress = 1
	if ctx.Err() == context.Canceled {
		job.Status = adminJobStatusCanceled
		job.Error = "job canceled"
		return
	}
	if err != nil {
		job.Status = adminJobStatusFailed
		job.Error = err.Error()
		return
	}
	job.Status = adminJobStatusCompleted
	job.Result = result
}

func (s *adminJobStore) get(id string) (*adminJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	return cloneAdminJob(job), true
}

func (s *adminJobStore) list() []*adminJob {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*adminJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		out = append(out, cloneAdminJob(job))
	}
	return out
}

func (s *adminJobStore) cancelJob(id string) (*adminJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	switch job.Status {
	case adminJobStatusCompleted, adminJobStatusFailed, adminJobStatusCanceled:
	default:
		if job.cancel != nil {
			job.cancel()
		}
		now := time.Now().UTC()
		job.Status = adminJobStatusCanceled
		job.FinishedAt = &now
		job.Progress = 1
		job.Error = "job canceled"
	}
	return cloneAdminJob(job), true
}

func cloneAdminJob(job *adminJob) *adminJob {
	copy := *job
	copy.cancel = nil
	if job.Params != nil {
		copy.Params = make(map[string]interface{}, len(job.Params))
		for k, v := range job.Params {
			copy.Params[k] = v
		}
	}
	return &copy
}

func (s *HTTPServer) submitCheckJob(quick bool) *adminJob {
	job, ctx := s.adminJobs.create("check", map[string]interface{}{"quick": quick})
	go s.adminJobs.run(job.ID, ctx, func(ctx context.Context) (interface{}, error) {
		return s.database.CheckWithOptionsContext(ctx, application.CheckOptions{Quick: quick})
	})
	return job
}

func (s *HTTPServer) submitQualityScanJob(studyID string, opts quality.DetectorOptions) *adminJob {
	job, ctx := s.adminJobs.create("quality_scan", map[string]interface{}{
		"study_id":         studyID,
		"detector_options": opts.Normalize(),
	})
	go s.adminJobs.run(job.ID, ctx, func(ctx context.Context) (interface{}, error) {
		return s.database.ScanQualityContext(ctx, studyID, opts)
	})
	return job
}

// listAdminJobs godoc
// @Summary      List admin jobs
// @Description  List integrity-check and quality-scan jobs
// @Tags         admin
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Router       /api/v1/admin/jobs [get]
func (s *HTTPServer) listAdminJobs(w http.ResponseWriter, _ *http.Request) {
	jobs := s.adminJobs.list()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"count": len(jobs),
		"jobs":  jobs,
	})
}

// createAdminJob godoc
// @Summary      Create an admin job
// @Description  Submit an integrity check or quality scan
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request  body  map[string]interface{}  true  "Job request"
// @Success      202  {object}  adminJob
// @Failure      400  {object}  map[string]string
// @Router       /api/v1/admin/jobs [post]
func (s *HTTPServer) createAdminJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type            string                  `json:"type"`
		Quick           bool                    `json:"quick"`
		StudyID         string                  `json:"study_id"`
		DetectorOptions quality.DetectorOptions `json:"detector_options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	switch strings.TrimSpace(req.Type) {
	case "check":
		writeJSON(w, http.StatusAccepted, s.submitCheckJob(req.Quick))
	case "quality_scan":
		if strings.TrimSpace(req.StudyID) == "" {
			writeError(w, http.StatusBadRequest, "study_id is required for quality_scan")
			return
		}
		opts := req.DetectorOptions.Normalize()
		if err := opts.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, s.submitQualityScanJob(strings.TrimSpace(req.StudyID), opts))
	default:
		writeError(w, http.StatusBadRequest, "job type must be one of: check, quality_scan")
	}
}

// getAdminJob godoc
// @Summary      Get an admin job
// @Description  Return one admin job by ID
// @Tags         admin
// @Produce      json
// @Param        jobID  path  string  true  "Job ID"
// @Success      200  {object}  adminJob
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/admin/jobs/{jobID} [get]
func (s *HTTPServer) getAdminJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobID")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.adminJobs.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// cancelAdminJob godoc
// @Summary      Cancel an admin job
// @Description  Request cancellation of a queued or running admin job
// @Tags         admin
// @Produce      json
// @Param        jobID  path  string  true  "Job ID"
// @Success      200  {object}  adminJob
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/admin/jobs/{jobID} [delete]
func (s *HTTPServer) cancelAdminJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobID")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.adminJobs.cancelJob(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}
