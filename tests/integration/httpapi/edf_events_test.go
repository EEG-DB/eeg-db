//go:build cgo

package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	edffixture "github.com/eegdb/eegdb-storage/pkg/testfixture/edf"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIImportEDFPlusEventsQuery(t *testing.T) {
	server, tmpDir := setupTestServer(t)
	edfPath, _, err := edffixture.CreateAnnotatedEDFForTest(tmpDir)
	require.NoError(t, err)

	study, err := server.Database.Imports().ImportEDF(context.Background(), edfPath, domain.StudyAttrs{Lab: "annot_api"})
	require.NoError(t, err)
	require.NotEmpty(t, study.Events)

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
