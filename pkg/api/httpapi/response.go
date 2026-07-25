package httpapi

import (
	"encoding/json"
	"net/http"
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

// --- Study handlers ---

// CreateStudyRequest represents the request body for creating a study
// @Description Request body for creating a new study
