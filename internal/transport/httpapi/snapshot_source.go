package httpapi

import (
	"errors"
	"net/http"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"

	"github.com/EEG-DB/eeg-db/pkg/auth"
)

func (s *HTTPServer) registerDatasetRoutes(mux *http.ServeMux) {

	const datasets = "/api/v1/databases/{databaseID}/datasets"
	mux.HandleFunc("POST "+datasets, s.platformHandler(auth.PermissionWrite, (*databaseScope).freezeDataset))
	mux.HandleFunc("GET "+datasets, s.platformHandler(auth.PermissionRead, (*databaseScope).readDataset))
	mux.HandleFunc("GET "+datasets+"/{snapshotID}", s.platformHandler(auth.PermissionRead, (*databaseScope).readDataset))
	mux.HandleFunc("GET "+datasets+"/{snapshotID}/check", s.platformHandler(auth.PermissionRead, (*databaseScope).checkDataset))
}

func (s *databaseScope) freezeDataset(w http.ResponseWriter, r *http.Request) {
	var req storage.DatasetRequest
	if err := platformBody(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()
	actor, ok := auth.PrincipalFromContext(r.Context())
	if !ok || actor.Username == "" {
		writeError(w, http.StatusUnauthorized, "authenticated account required")
		return
	}
	snapshot, err := s.services.Freeze(r.Context(), actor.Username, req, s.maxReadSamples)
	if err != nil {
		if errors.Is(err, storage.ErrCatalogUnavailable) || errors.Is(err, storage.ErrCatalogMismatch) || errors.Is(err, storage.ErrInvalidArgument) || errors.Is(err, storage.ErrConflict) || errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrBusy) || errors.Is(err, storage.ErrLimitExceeded) {
			writeServiceError(w, err)
		} else {
			s.logger.Error("dataset publication failed", "error", err)
			writeError(w, http.StatusInternalServerError, "dataset publication failed")
		}
		return
	}
	s.auditRequest(r, "freeze_dataset", "", map[string]any{"snapshot_id": snapshot.SnapshotID, "members": len(snapshot.Members)})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, snapshot)
}

func (s *databaseScope) readDataset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("snapshotID")
	var result any
	var err error
	if id == "" {
		result, err = s.services.ListDatasets(r.Context())
	} else {
		result, err = s.services.Manifest(r.Context(), id)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (s *databaseScope) checkDataset(w http.ResponseWriter, r *http.Request) {
	report, err := s.services.CheckDataset(r.Context(), r.PathValue("snapshotID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, report)
}
