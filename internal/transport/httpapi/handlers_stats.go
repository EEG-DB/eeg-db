package httpapi

import (
	"net/http"
	"strconv"
)

// handleStats returns database statistics.
// @Summary      Get database stats
// @Description  Get database and memtable statistics
// @Tags         system
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Param        databaseID  path  string  true  "Database ID"
// @Router       /api/v1/databases/{databaseID}/stats [get]
func (s *databaseScope) handleStats(w http.ResponseWriter, r *http.Request) {

	stats, err := s.services.Stats(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	memtableStats := s.services.MemTableStats()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"db":       stats,
		"memtable": memtableStats,
	})
}

// --- Helper functions ---

func pathStudyAndChannel(r *http.Request) (string, uint16, bool) {
	studyID := r.PathValue("studyID")
	chID, err := strconv.ParseUint(r.PathValue("channelID"), 10, 16)
	if err != nil {
		return "", 0, false
	}
	return studyID, uint16(chID), true
}
