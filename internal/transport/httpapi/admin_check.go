package httpapi

import (
	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"net/http"
	"strings"
)

// handleAdminCheck runs a read-only integrity check.
// @Summary      Check database integrity
// @Description  Run a synchronous check or submit an asynchronous integrity job
// @Tags         admin
// @Produce      json
// @Param        quick  query  bool  false  "Skip expensive checksum verification"
// @Param        async  query  bool  false  "Submit as an asynchronous job"
// @Success      200  {object}  storageapi.IntegrityCheckResult
// @Success      202  {object}  application.AdminJob
// @Failure      409  {object}  storageapi.IntegrityCheckResult
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/check [get]
func (s *databaseScope) handleAdminCheck(w http.ResponseWriter, r *http.Request) {
	quick := r.URL.Query().Get("quick")
	quickMode := quick == "1" || strings.EqualFold(quick, "true")
	async := r.URL.Query().Get("async")
	if async == "1" || strings.EqualFold(async, "true") {
		writeJSON(w, http.StatusAccepted, s.adminJobs.SubmitCheck(quickMode))
		return
	}

	result, err := s.services.CheckWithOptions(r.Context(), storageapi.IntegrityCheckOptions{Quick: quickMode})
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

// handleAdminCheckJob godoc
// @Summary      Get integrity-check job
// @Description  Return the status and result of an asynchronous integrity check
// @Tags         admin
// @Produce      json
// @Param        jobID  path  string  true  "Job ID"
// @Success      200  {object}  application.AdminJob
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/check/jobs/{jobID} [get]
func (s *databaseScope) handleAdminCheckJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobID")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.adminJobs.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "check job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}
