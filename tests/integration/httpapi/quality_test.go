package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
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

func TestAPIChannelQueryQualityMarksAndFilter(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality query",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})
	_, err := server.Database.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2, 3, 4},
	})
	require.NoError(t, err)
	require.NoError(t, server.Database.FlushMemTable(context.Background(), study.StudyID))

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality", map[string]interface{}{
		"channel_id":  0,
		"start_index": 1,
		"end_index":   3,
		"type":        domain.QualityTypeFlatline,
		"severity":    domain.QualitySeverityUnusable,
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
			{"channel_id": 0, "label": "Fp1", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 1000},
		},
	})
	ch := uint16(0)
	_, err := server.Database.Quality().AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: 100,
		EndIndex:   500,
		Type:       domain.QualityTypeEyeBlink,
		Severity:   domain.QualitySeverityBad,
		Source:     domain.QualitySourceManual,
	})

	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/quality/score?channel=0&idx_start=0&idx_end=1000", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp domain.QualityScore
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, study.StudyID, resp.StudyID)
	require.NotNil(t, resp.ChannelID)
	assert.Equal(t, uint16(0), *resp.ChannelID)
	assert.Less(t, resp.Score, 100.0)
	assert.NotEmpty(t, resp.Grade)
	assert.Greater(t, resp.IssueBreakdown[domain.QualityTypeEyeBlink], 0.0)
	assert.Contains(t, resp.DominantIssues, domain.QualityTypeEyeBlink)
}

func TestAPIQualityScoresReturnsStudyChannelAndRangeScores(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality scores",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Fp1", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 1000},
			{"channel_id": 1, "label": "Cz", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 1000},
		},
	})
	ch0 := uint16(0)
	ch1 := uint16(1)
	_, err := server.Database.Quality().AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch0,
		StartIndex: 100,
		EndIndex:   300,
		Type:       domain.QualityTypeEyeBlink,
		Severity:   domain.QualitySeverityBad,
		Source:     domain.QualitySourceManual,
	})

	require.NoError(t, err)
	_, err = server.Database.Quality().AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch1,
		StartIndex: 600,
		EndIndex:   900,
		Type:       domain.QualityTypeLineNoise,
		Severity:   domain.QualitySeverityWarning,
		Source:     domain.QualitySourceManual,
	})

	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/quality/scores?channels=0,1&idx_start=0&idx_end=1000&range_samples=500", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Study        domain.QualityScore   `json:"study"`
		Channels     []domain.QualityScore `json:"channels"`
		Ranges       []domain.QualityScore `json:"ranges"`
		RangeSamples uint64                `json:"range_samples"`
		RangeStep    uint64                `json:"range_step"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, study.StudyID, resp.Study.StudyID)
	assert.Less(t, resp.Study.Score, 100.0)
	require.Len(t, resp.Channels, 2)
	require.Len(t, resp.Ranges, 4)
	assert.Equal(t, uint64(500), resp.RangeSamples)
	assert.Equal(t, uint64(500), resp.RangeStep)
	assert.Equal(t, uint64(0), resp.Ranges[0].StartIndex)
	assert.Equal(t, uint64(500), resp.Ranges[0].EndIndex)
	require.NotNil(t, resp.Ranges[0].ChannelID)
	assert.Equal(t, uint16(0), *resp.Ranges[0].ChannelID)
	assert.Contains(t, resp.Channels[0].DominantIssues, domain.QualityTypeEyeBlink)
	assert.Contains(t, resp.Channels[1].DominantIssues, domain.QualityTypeLineNoise)
}

func TestAPIQualityScanUsesConfigurableOptions(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality scan options",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Cz", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})
	samples := make([]int16, 256)
	for i := range samples {
		samples[i] = 42
	}
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(samples)), samples)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality/scan", map[string]interface{}{
		"window_samples":       64,
		"flatline_min_samples": 32,
		"line_frequency":       60,
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		DetectorOptions struct {
			WindowSamples      int     `json:"window_samples"`
			FlatlineMinSamples int     `json:"flatline_min_samples"`
			LineFrequency      float64 `json:"line_frequency"`
			LineNoiseBadRatio  float64 `json:"line_noise_bad_ratio"`
		} `json:"detector_options"`
		Annotations []domain.QualityAnnotation `json:"annotations"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 64, resp.DetectorOptions.WindowSamples)
	assert.Equal(t, 32, resp.DetectorOptions.FlatlineMinSamples)
	assert.Equal(t, 60.0, resp.DetectorOptions.LineFrequency)
	assert.Greater(t, resp.DetectorOptions.LineNoiseBadRatio, 0.0)
	assert.NotEmpty(t, resp.Annotations)
}

func TestAPIQualityScanAsyncJob(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality scan async",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Cz", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})
	samples := make([]int16, 256)
	for i := range samples {
		samples[i] = 42
	}
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(samples)), samples)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality/scan?async=1", map[string]interface{}{
		"window_samples":       64,
		"flatline_min_samples": 32,
	})
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	var started map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &started))
	jobID := started["job_id"].(string)
	require.NotEmpty(t, jobID)
	assert.Equal(t, "quality_scan", started["type"])

	got := waitForAdminJob(t, server, jobID)
	require.Equal(t, "completed", got["status"])
	assert.NotNil(t, got["result"])
}

func TestAdminJobsSubmitQualityScan(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "admin quality scan",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Cz", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/admin/jobs", map[string]interface{}{
		"type":     "quality_scan",
		"study_id": study.StudyID,
		"detector_options": map[string]interface{}{
			"window_samples":       64,
			"flatline_min_samples": 32,
		},
	})
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	var started map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &started))
	jobID := started["job_id"].(string)
	require.NotEmpty(t, jobID)
	assert.Equal(t, "quality_scan", started["type"])

	got := waitForAdminJob(t, server, jobID)
	require.Equal(t, "completed", got["status"])
	assert.NotNil(t, got["result"])
}

func TestAPIQualityScanRejectsInvalidOptions(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "quality invalid options",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Cz", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/quality/scan", map[string]interface{}{
		"saturation_ratio": 2,
	})
	require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "saturation_ratio")
}
