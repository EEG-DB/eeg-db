package api

import (
	"net/http"
	"strings"

	"github.com/eegdb/eegdb/pkg/db"
)

// handleAdminCheck runs a read-only integrity check.
func (s *Server) handleAdminCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	quick := r.URL.Query().Get("quick")
	result, err := s.database.CheckWithOptions(db.CheckOptions{
		Quick: quick == "1" || strings.EqualFold(quick, "true"),
	})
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
