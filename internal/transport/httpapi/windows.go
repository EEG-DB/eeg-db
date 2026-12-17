package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/EEG-DB/eeg-db/internal/application"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
)

type windowsRequest struct {
	SnapshotID string                     `json:"snapshot_id,omitempty"`
	Windows    []application.SignalWindow `json:"windows"`
}

type windowsResponse struct {
	SnapshotID string                     `json:"snapshot_id,omitempty"`
	Windows    []application.WindowResult `json:"windows"`
}

func (s *HTTPServer) registerWindowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/databases/{databaseID}/windows",
		s.databaseHandler(auth.PermissionRead, (*databaseScope).handleWindows))
}

// handleWindows godoc
// @Summary Read finite signal windows from multiple recordings in request order
// @Description Supply half-open sample indices or recording-relative microseconds. Optional snapshot_id selects one frozen dataset for the entire batch.
// @Tags channels
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param request body windowsRequest true "One to 256 windows"
// @Success 200 {object} map[string]interface{}
// @Failure 400,404,413,422,429 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/windows [post]
func (s *databaseScope) handleWindows(w http.ResponseWriter, r *http.Request) {
	release, ok := s.acquireQuerySlot(w)
	if !ok {
		return
	}
	defer release()
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	var request windowsRequest
	err := decoder.Decode(&request)
	if err == nil {
		if err = decoder.Decode(new(any)); err == nil {
			err = errors.New("unexpected trailing JSON")
		} else if err == io.EOF {
			err = nil
		}
	}
	if err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "window request exceeds 1 MiB")
		} else {
			writeError(w, http.StatusBadRequest, "invalid windows request JSON")
		}
		return
	}
	studies, signals, closeSource, err := s.resolveWindowSource(r.Context(), request.SnapshotID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer closeSource()
	results, err := application.QueryWindows(r.Context(), studies, signals, request.Windows, s.maxQuerySamples, s.maxReadSamples)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	for i, result := range results {
		window := request.Windows[i]
		s.auditRequest(r, audit.ActionQueryChannels, result.StudyID, map[string]any{
			"snapshot_id": request.SnapshotID, "window": i, "channel_ids": window.Channels,
			"idx_start": result.StartIndex, "idx_end": result.EndIndex, "sample_count": result.SampleCount,
			"physical": window.Physical, "reference_ids": window.References,
		})
	}
	writeJSON(w, http.StatusOK, windowsResponse{SnapshotID: request.SnapshotID, Windows: results})
}
