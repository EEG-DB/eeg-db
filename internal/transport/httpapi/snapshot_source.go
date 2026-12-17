package httpapi

import (
	"context"
	"errors"
	"net/http"

	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

func (s *databaseScope) resolveWindowSource(ctx context.Context, snapshotID string) (application.StudyMetadataReader, application.MultiSignalQueryService, func(), error) {
	if snapshotID == "" {
		return s.services.StudyService, s.services.MultiSignalQueryService, func() {}, nil
	}
	if s.archive == nil {
		return nil, nil, nil, storage.NotFound("snapshot", snapshotID)
	}
	if err := s.setPlatformKey(requestctx.DatabaseID(ctx)); err != nil {
		return nil, nil, nil, errors.New("cannot identify database instance")
	}
	reader, err := s.archive.Snapshot(ctx, s.platformKey, snapshotID)
	if err != nil {
		return nil, nil, nil, err
	}
	return reader, application.NewMultiSignalQueryService(reader, reader), func() {}, nil
}

func (s *HTTPServer) registerDatasetRoutes(mux *http.ServeMux) {
	if s.archive == nil {
		return
	}
	const datasets = "/api/v1/databases/{databaseID}/datasets"
	mux.HandleFunc("POST "+datasets, s.platformHandler(auth.PermissionWrite, (*databaseScope).freezeDataset))
	mux.HandleFunc("GET "+datasets, s.platformHandler(auth.PermissionRead, (*databaseScope).readDataset))
	mux.HandleFunc("GET "+datasets+"/{snapshotID}", s.platformHandler(auth.PermissionRead, (*databaseScope).readDataset))
	mux.HandleFunc("GET "+datasets+"/{snapshotID}/check", s.platformHandler(auth.PermissionRead, (*databaseScope).checkDataset))
}

func (s *databaseScope) freezeDataset(w http.ResponseWriter, r *http.Request) {
	var req platform.DatasetRequest
	if err := platformBody(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()
	lease, err := s.serviceResolver.AcquireTCP(requestctx.DatabaseID(r.Context()))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	defer lease.Release()
	snapshot, err := s.archive.Freeze(r.Context(), s.platformKey, requestOperator(r), lease.Services, req, s.maxReadSamples)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidArgument) || errors.Is(err, storage.ErrConflict) || errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrBusy) || errors.Is(err, storage.ErrLimitExceeded) {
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
		result, err = s.archive.List(r.Context(), s.platformKey)
	} else {
		result, err = s.archive.Manifest(r.Context(), s.platformKey, id)
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (s *databaseScope) checkDataset(w http.ResponseWriter, r *http.Request) {
	report, err := s.archive.Check(r.Context(), s.platformKey, r.PathValue("snapshotID"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, report)
}
