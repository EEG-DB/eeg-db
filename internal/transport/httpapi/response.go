package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/eegdb/eegdb-storage/pkg/errdefs"
)

// response helpers

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, errdefs.ErrInvalidArgument):
		status = http.StatusBadRequest
	case errors.Is(err, errdefs.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, errdefs.ErrAlreadyExists), errors.Is(err, errdefs.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, errdefs.ErrBusy):
		status = http.StatusServiceUnavailable
	case errors.Is(err, errdefs.ErrLimitExceeded):
		status = http.StatusRequestEntityTooLarge
	}
	writeError(w, status, err.Error())
}

// --- Study handlers ---

// CreateStudyRequest represents the request body for creating a study
// @Description Request body for creating a new study
