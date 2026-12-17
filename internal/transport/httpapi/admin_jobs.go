package httpapi

import (
	"encoding/json"
	storageapi "github.com/EEG-DB/eegdb-storage"
	"net/http"
	"strings"

	"github.com/EEG-DB/eeg-db/pkg/audit"
)

// listAdminJobs godoc
// @Summary      List admin jobs
// @Description  List integrity-check and quality-scan jobs
// @Tags         admin
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/jobs [get]
func (s *databaseScope) listAdminJobs(w http.ResponseWriter, _ *http.Request) {
	jobs := s.adminJobs.List()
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
// @Success      202  {object}  application.AdminJob
// @Failure      400  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/jobs [post]
func (s *databaseScope) createAdminJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type            string                            `json:"type"`
		Quick           bool                              `json:"quick"`
		StudyID         string                            `json:"study_id"`
		DetectorOptions storageapi.QualityDetectorOptions `json:"detector_options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	switch strings.TrimSpace(req.Type) {
	case "check":
		writeJSON(w, http.StatusAccepted, s.adminJobs.SubmitCheck(req.Quick))
	case "quality_scan":
		studyID := strings.TrimSpace(req.StudyID)
		if studyID == "" {
			writeError(w, http.StatusBadRequest, "study_id is required for quality_scan")
			return
		}
		job := s.adminJobs.SubmitQualityScan(studyID, req.DetectorOptions)
		s.auditRequest(r, audit.ActionScanQuality, studyID, map[string]interface{}{
			"async": true, "job_id": job.ID,
		})
		writeJSON(w, http.StatusAccepted, job)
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
// @Success      200  {object}  application.AdminJob
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/jobs/{jobID} [get]
func (s *databaseScope) getAdminJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobID")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.adminJobs.Get(id)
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
// @Success      200  {object}  application.AdminJob
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/admin/jobs/{jobID} [delete]
func (s *databaseScope) cancelAdminJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobID")
	if id == "" {
		writeError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	job, ok := s.adminJobs.Cancel(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}
