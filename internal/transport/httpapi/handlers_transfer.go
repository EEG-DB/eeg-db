package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/EEG-DB/eeg-db/pkg/audit"
)

// handleExportEDF exports a study to EDF format
// @Summary      Export EDF file
// @Description  Export a study to EDF format for download
// @Tags         studies
// @Accept       json
// @Produce      octet-stream
// @Param        studyID  path      string  true  "Study ID"
// @Success      200  {file}    binary  "EDF file"
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/studies/{studyID}/export [post]
func (s *databaseScope) handleExportEDF(w http.ResponseWriter, r *http.Request) {

	studyID := r.PathValue("studyID")
	if studyID == "" {
		writeError(w, http.StatusBadRequest, "study_id is required")
		return
	}

	artifact, err := s.services.ExportEDF(r.Context(), studyID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer artifact.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-EEGDB-Source-File-Format", artifact.SourceFileFormat)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", artifact.Filename))
	s.auditRequest(r, audit.ActionExportEDF, studyID, map[string]interface{}{
		"format": artifact.SourceFileFormat,
		"output": artifact.Filename,
	})
	http.ServeContent(w, r, artifact.Filename, time.Time{}, artifact.Content)
}

// --- Data query handlers ---

// ChannelDataResponse represents channel query response
// @Description Response for channel data query
