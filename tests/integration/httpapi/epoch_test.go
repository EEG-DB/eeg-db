package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/quality"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQueryEpochs(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "F3", "sample_rate": 1000, "data_type": 1, "physical_min": -500, "physical_max": 500},
			{"channel_id": 1, "label": "F4", "sample_rate": 1000, "data_type": 1, "physical_min": -500, "physical_max": 500},
		},
	})
	values := make([]int16, 2000)
	for i := range values {
		values[i] = int16(i % 256)
	}
	indices := makeIndices(len(values))
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, indices, values)
	require.NoError(t, err)
	_, err = server.Database.WriteSampleBatch(context.Background(), study.StudyID, 1, indices, values)
	require.NoError(t, err)
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 1000000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1", Source: "bids"},
	}))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/epochs?type=stimulus&code=target&channels=0,1&pre_ms=100&post_ms=200", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count  int `json:"count"`
		Epochs []struct {
			StartIndex uint64 `json:"idx_start"`
			EndIndex   uint64 `json:"idx_end"`
			Channels   []struct {
				ChannelID   uint16  `json:"channel_id"`
				SampleCount int     `json:"sample_count"`
				Samples     []int16 `json:"samples"`
			} `json:"channels"`
		} `json:"epochs"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Equal(t, 1, resp.Count)
	require.Len(t, resp.Epochs, 1)
	assert.Equal(t, uint64(900), resp.Epochs[0].StartIndex)
	assert.Equal(t, uint64(1200), resp.Epochs[0].EndIndex)
	require.Len(t, resp.Epochs[0].Channels, 2)
	assert.Equal(t, 300, resp.Epochs[0].Channels[0].SampleCount)
}

func TestAPIQueryEpochsRejectArtifact(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "F3", "sample_rate": 1000, "data_type": 1},
		},
	})
	values := make([]int16, 2000)
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(values)), values)
	require.NoError(t, err)
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 1000000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1"},
		{Type: domain.EventTypeArtifact, Onset: 950000, Duration: 100000, ChannelID: 0xFFFF, Code: "blink", Source: "auto_detector"},
	}))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/epochs?type=stimulus&channels=0&pre_ms=100&post_ms=100&reject_artifact=1", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count         int `json:"count"`
		RejectedCount int `json:"rejected_count"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 0, resp.Count)
	assert.Equal(t, 1, resp.RejectedCount)
}

func TestAPIQueryEpochsRejectQualityArtifact(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "F3", "sample_rate": 1000, "data_type": 1},
		},
	})
	values := make([]int16, 1000)
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(values)), values)
	require.NoError(t, err)
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 100000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1"},
	}))
	opts := quality.DefaultDetectorOptions()
	opts.WindowSamples = 128
	opts.FlatlineMinSamples = 64
	_, err = server.Database.Quality().ScanQuality(context.Background(), study.StudyID, opts)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/epochs?type=stimulus&channels=0&pre_ms=50&post_ms=50&reject_artifact=1", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count         int `json:"count"`
		RejectedCount int `json:"rejected_count"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 0, resp.Count)
	assert.Equal(t, 1, resp.RejectedCount)
}
