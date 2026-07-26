package httpapi_test

import (
	"context"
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
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(samples)), samples)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/psd?channels=0&idx_start=0&idx_end=200&window_sec=1&overlap=0.5&fmax=50", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Channels []struct {
			ChannelID   uint16 `json:"channel_id"`
			SampleCount int    `json:"sample_count"`
			PSD         struct {
				Frequencies []float64 `json:"freqs"`
				Power       []float64 `json:"power"`
				Bands       map[string]struct {
					Power float64 `json:"power"`
				} `json:"bands"`
			} `json:"psd"`
		} `json:"channels"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(t, resp.Channels, 1)
	assert.Equal(t, uint16(0), resp.Channels[0].ChannelID)
	assert.Equal(t, 200, resp.Channels[0].SampleCount)
	require.NotEmpty(t, resp.Channels[0].PSD.Frequencies)
	require.Len(t, resp.Channels[0].PSD.Power, len(resp.Channels[0].PSD.Frequencies))
	assert.Greater(t, resp.Channels[0].PSD.Bands["alpha"].Power, resp.Channels[0].PSD.Bands["theta"].Power)
}

func TestAPIQueryMultiPSD(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "O1", "sample_rate": 100, "data_type": 1, "physical_min": -500, "physical_max": 500, "unit": "uV"},
			{"channel_id": 1, "label": "C3", "sample_rate": 100, "data_type": 1, "physical_min": -500, "physical_max": 500, "unit": "uV"},
		},
	})
	alpha := make([]int16, 200)
	beta := make([]int16, 200)
	for i := range alpha {
		tsec := float64(i) / 100.0
		alpha[i] = int16(1000 * math.Sin(2*math.Pi*10*tsec))
		beta[i] = int16(1000 * math.Sin(2*math.Pi*20*tsec))
	}
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(alpha)), alpha)
	require.NoError(t, err)
	_, err = server.Database.WriteSampleBatch(context.Background(), study.StudyID, 1, makeIndices(len(beta)), beta)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/psd?channels=0,1&idx_start=0&idx_end=200&window_sec=1&overlap=0.5&fmax=50", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Channels []struct {
			ChannelID   uint16 `json:"channel_id"`
			SampleCount int    `json:"sample_count"`
			PSD         struct {
				Bands map[string]struct {
					Power float64 `json:"power"`
				} `json:"bands"`
			} `json:"psd"`
		} `json:"channels"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(t, resp.Channels, 2)
	assert.Equal(t, uint16(0), resp.Channels[0].ChannelID)
	assert.Equal(t, 200, resp.Channels[0].SampleCount)
	assert.Greater(t, resp.Channels[0].PSD.Bands["alpha"].Power, resp.Channels[0].PSD.Bands["beta"].Power)
	assert.Equal(t, uint16(1), resp.Channels[1].ChannelID)
	assert.Greater(t, resp.Channels[1].PSD.Bands["beta"].Power, resp.Channels[1].PSD.Bands["alpha"].Power)
}
