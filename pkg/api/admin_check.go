package api

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eegdb/eegdb/pkg/db"
)

type checkJob struct {
	ID         string          `json:"job_id"`
	Status     string          `json:"status"`
	Quick      bool            `json:"quick"`
	CreatedAt  time.Time       `json:"created_at"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	Result     *db.CheckResult `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type checkJobStore struct {
	mu   sync.RWMutex
	seq  atomic.Uint64
	jobs map[string]*checkJob
}

func newCheckJobStore() *checkJobStore {
	return &checkJobStore{jobs: make(map[string]*checkJob)}
}

func (s *checkJobStore) create(quick bool) *checkJob {
	id := fmt.Sprintf("check-%d", s.seq.Add(1))
	job := &checkJob{
		ID:        id,
		Status:    "running",
		Quick:     quick,
		CreatedAt: time.Now().UTC(),
	}
	s.mu.Lock()
	s.jobs[id] = job
	s.mu.Unlock()
	return job
}

func (s *checkJobStore) finish(id string, result *db.CheckResult, err error) {
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return
	}
	job.FinishedAt = &now
	if err != nil {
		job.Status = "failed"
		job.Error = err.Error()
		return
	}
	job.Status = "completed"
	job.Result = result
}

func (s *checkJobStore) get(id string) (*checkJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	copy := *job
	return &copy, true
}

// handleAdminCheck runs a read-only integrity check.
func (s *Server) handleAdminCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	quick := r.URL.Query().Get("quick")
	quickMode := quick == "1" || strings.EqualFold(quick, "true")
	async := r.URL.Query().Get("async")
	if async == "1" || strings.EqualFold(async, "true") {
		job := s.checkJobs.create(quickMode)
		go func(jobID string) {
			result, err := s.database.CheckWithOptions(db.CheckOptions{Quick: quickMode})
			s.checkJobs.finish(jobID, result, err)
		}(job.ID)
		writeJSON(w, http.StatusAccepted, job)
		return
	}

	result, err := s.database.CheckWithOptions(db.CheckOptions{Quick: quickMode})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status := http.StatusOK
	if !result.OK {
		status = http.StatusConflict
	}
	writeJSON(w, status, result)
}

func (s *Server) handleAdminCheckJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/check/jobs/")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.checkJobs.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "check job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}
