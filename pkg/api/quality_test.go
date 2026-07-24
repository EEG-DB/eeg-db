package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQualityManualAnnotation(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": common.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", map[string]interface{}{
		"channel_id":  0,
		"start_index": 5,
		"end_index":   10,
		"type":        common.QualityTypeFlatline,
		"severity":    common.QualitySeverityUnusable,
		"metrics": map[string]interface{}{
			"variance": 0,
		},
	})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/quality?channel=0", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var resp struct {
		Count       int                        `json:"count"`
		Annotations []common.QualityAnnotation `json:"annotations"`
		Summaries   []common.QualitySummary    `json:"summaries"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp.Count)
	require.Len(t, resp.Annotations, 1)
	assert.Equal(t, common.QualityTypeFlatline, resp.Annotations[0].Type)
	assert.NotEmpty(t, resp.Summaries)
}

func TestAPIChannelQueryQualityMarksAndFilter(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality query",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": common.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})
	_, err := server.database.WriteContinuousBatch(study.StudyID, 0, 0, common.DataTypeADC_RAW_INT16, []int16{1, 2, 3, 4})
	require.NoError(t, err)
	require.NoError(t, server.database.FlushMemTable(study.StudyID))

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", map[string]interface{}{
		"channel_id":  0,
		"start_index": 1,
		"end_index":   3,
		"type":        common.QualityTypeFlatline,
		"severity":    common.QualitySeverityUnusable,
	})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/channels/0/data?idx_start=0&idx_end=4&include_quality_marks=1", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var okResp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &okResp))
	require.Len(t, okResp["quality_annotations"], 1)

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/channels/0/data?idx_start=0&idx_end=4&quality_filter=exclude_unusable", nil)
	require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "quality_annotations")
}

func TestAPIQualityScore(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality score",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": common.DataTypeADC_RAW_INT16, "sample_rate": 1000},
		},
	})
	ch := uint16(0)
	_, err := server.database.AddQualityAnnotation(common.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: 100,
		EndIndex:   500,
		Type:       common.QualityTypeEyeBlink,
		Severity:   common.QualitySeverityBad,
		Source:     common.QualitySourceManual,
	})
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/quality/score?channel=0&idx_start=0&idx_end=1000", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp common.QualityScore
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, study.StudyID, resp.StudyID)
	require.NotNil(t, resp.ChannelID)
	assert.Equal(t, uint16(0), *resp.ChannelID)
	assert.Less(t, resp.Score, 100.0)
	assert.NotEmpty(t, resp.Grade)
	assert.Greater(t, resp.IssueBreakdown[common.QualityTypeEyeBlink], 0.0)
	assert.Contains(t, resp.DominantIssues, common.QualityTypeEyeBlink)
}
