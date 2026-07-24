package api

import (
	"net/http"
	"strings"

	"github.com/eegdb/eegdb/pkg/db"
)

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
		writeJSON(w, http.StatusAccepted, s.submitCheckJob(quickMode))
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
	job, ok := s.adminJobs.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "check job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}
