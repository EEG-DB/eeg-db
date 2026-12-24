package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// The JSON encoder writes only after serialization succeeds. Defer the HTTP
// status until that write, without copying another full signal response.
type jsonResponse struct {
	http.ResponseWriter
	status int
}

func (r *jsonResponse) Write(p []byte) (int, error) {
	if r.status != 0 {
		r.WriteHeader(r.status)
		r.status = 0
	}
	return r.ResponseWriter.Write(p)
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	response := &jsonResponse{ResponseWriter: w, status: status}
	if err := json.NewEncoder(response).Encode(data); err != nil && response.status != 0 {
		var valueErr *json.UnsupportedValueError
		if errors.As(err, &valueErr) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error":"response contains a value not representable in JSON, such as NaN or Infinity"}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"cannot encode JSON response"}`)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, storageapi.ErrInvalidArgument):
		status = http.StatusBadRequest
	case errors.Is(err, storageapi.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, storageapi.ErrAlreadyExists), errors.Is(err, storageapi.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, storageapi.ErrBusy), errors.Is(err, storageapi.ErrCatalogUnavailable), errors.Is(err, storageapi.ErrCatalogMismatch):
		status = http.StatusServiceUnavailable
	case errors.Is(err, storageapi.ErrLimitExceeded):
		status = http.StatusRequestEntityTooLarge
	}
	writeError(w, status, err.Error())
}

// --- Study handlers ---

// CreateStudyRequest represents the request body for creating a study
// @Description Request body for creating a new study
