package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQualityManualAnnotation(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", map[string]interface{}{
		"channel_id":  0,
		"start_index": 5,
		"end_index":   10,
		"type":        domain.QualityTypeFlatline,
		"severity":    domain.QualitySeverityUnusable,
		"metrics": map[string]interface{}{
			"variance": 0,
		},
	})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/quality?channel=0", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var resp struct {
		Count       int                        `json:"count"`
		Annotations []domain.QualityAnnotation `json:"annotations"`
		Summaries   []domain.QualitySummary    `json:"summaries"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp.Count)
	require.Len(t, resp.Annotations, 1)
	assert.Equal(t, domain.QualityTypeFlatline, resp.Annotations[0].Type)
	assert.NotEmpty(t, resp.Summaries)
}

func TestAPIQualityAnnotationRejectsInvalidDomainValues(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality validation",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})

	tests := []map[string]interface{}{
		{"channel_id": 0, "start_index": 1, "end_index": 2, "type": "invalid"},
		{"channel_id": 0, "start_index": 1, "end_index": 2, "type": domain.QualityTypeFlatline, "severity": "invalid"},
		{"channel_id": 0, "start_index": 2, "end_index": 1, "type": domain.QualityTypeFlatline},
		{"channel_id": 0, "start_index": 1, "end_index": 2, "type": domain.QualityTypeFlatline, "confidence": 2},
	}
	for _, body := range tests {
		rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", body)
		assert.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
	}

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", map[string]interface{}{
		"channel_id": 7, "start_index": 1, "end_index": 2, "type": domain.QualityTypeFlatline,
	})
	assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/0/data?quality_filter=invalid", nil)
	assert.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
}
