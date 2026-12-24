//go:build cgo

package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIUploadedEventsQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	study := &domain.Study{Attributes: domain.StudyAttrs{Lab: "annot_api"}}
	require.NoError(t, server.Database.CreateStudy(t.Context(), study))
	require.NoError(t, server.Database.Events().AppendEvents(t.Context(), study.StudyID, []domain.Event{{Type: "marker", Onset: 1000, Code: "stimulus", ChannelID: 0xffff, Source: "edf+"}}))
	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/events", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count  int            `json:"count"`
		Events []domain.Event `json:"events"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp.Count)
	require.Len(t, resp.Events, 1)
	assert.Equal(t, "stimulus", resp.Events[0].Code)
}
