package api

import (
	"encoding/json"
	"math"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQueryPSD(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "O1", "sample_rate": 100, "data_type": 1, "physical_min": -500, "physical_max": 500, "unit": "uV"},
		},
	})
	samples := make([]int16, 200)
	for i := range samples {
		tsec := float64(i) / 100.0
		samples[i] = int16(1000 * math.Sin(2*math.Pi*10*tsec))
	}
	_, err := server.database.WriteSampleBatch(study.StudyID, 0, makeIndices(len(samples)), samples)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/0/psd?idx_start=0&idx_end=200&window_sec=1&overlap=0.5&fmax=50", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		SampleCount int `json:"sample_count"`
		PSD         struct {
			Frequencies []float64 `json:"freqs"`
			Power       []float64 `json:"power"`
			Bands       map[string]struct {
				Power float64 `json:"power"`
			} `json:"bands"`
		} `json:"psd"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 200, resp.SampleCount)
	require.NotEmpty(t, resp.PSD.Frequencies)
	require.Len(t, resp.PSD.Power, len(resp.PSD.Frequencies))
	assert.Greater(t, resp.PSD.Bands["alpha"].Power, resp.PSD.Bands["theta"].Power)
}
