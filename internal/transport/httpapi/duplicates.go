package httpapi

import (
	"errors"
	"net/http"

	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

func (s *HTTPServer) registerDuplicateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/databases/{databaseID}/duplicates/check",
		s.databaseHandler(auth.PermissionRead, (*databaseScope).handleCheckDuplicates))
}

func (s *databaseScope) handleCheckDuplicates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StudyIDs []string `json:"study_ids"`
		Mode     string   `json:"mode"`
	}
	if !decodeAccountJSON(w, r, &req) {
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()
	// Use the typed indexed reader for this same authorized database.
	// HTTP's presentation queries may transform the original ADC values.
	lease, err := s.serviceResolver.AcquireTCP(requestctx.DatabaseID(r.Context()))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	defer lease.Release()
	report, err := application.CheckDuplicates(r.Context(), lease.Services, req.StudyIDs, req.Mode, s.maxReadSamples)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrNotFound), errors.Is(err, storage.ErrInvalidArgument),
			errors.Is(err, storage.ErrLimitExceeded), errors.Is(err, storage.ErrConflict):
			writeServiceError(w, err)
		default:
			writeError(w, http.StatusInternalServerError, "unable to read study fingerprints")
		}
		return
	}
	for _, fp := range report.Fingerprints {
		s.auditRequest(r, audit.Action("check_duplicates"), fp.StudyID, map[string]interface{}{
			"mode": report.Mode, "samples": fp.Samples,
		})
	}
	writeJSON(w, http.StatusOK, report)
}
