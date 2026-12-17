package httpapi_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/application"
	harness "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIQueryERP(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "Cz", "sample_rate": 1000, "data_type": 1},
		},
	})
	values := make([]int16, 3000)
	for i := range values {
		values[i] = int16(i)
	}
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(len(values)), values)
	require.NoError(t, err)
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 1000000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1"},
		{Type: domain.EventTypeStimulus, Onset: 2000000, ChannelID: 0xFFFF, Code: "target", TrialID: "t2"},
		{Type: domain.EventTypeStimulus, Onset: 2500000, ChannelID: 0xFFFF, Code: "standard", TrialID: "t3"},
	}))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/erp?type=stimulus&code=target&channels=0&pre_ms=1&post_ms=2", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count      int       `json:"count"`
		TimeAxisMS []float64 `json:"time_axis_ms"`
		Channels   []struct {
			ChannelID   uint16    `json:"channel_id"`
			Count       int       `json:"count"`
			SampleCount int       `json:"sample_count"`
			Mean        []float64 `json:"mean"`
			Std         []float64 `json:"std"`
			SEM         []float64 `json:"sem"`
		} `json:"channels"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, 2, resp.Count)
	require.Len(t, resp.TimeAxisMS, 3)
	require.Len(t, resp.Channels, 1)
	assert.Equal(t, uint16(0), resp.Channels[0].ChannelID)
	assert.Equal(t, 2, resp.Channels[0].Count)
	assert.Equal(t, 3, resp.Channels[0].SampleCount)
	require.Len(t, resp.Channels[0].Mean, 3)
	require.Len(t, resp.Channels[0].Std, 3)
	require.Len(t, resp.Channels[0].SEM, 3)
	assert.Equal(t, 1499.0, resp.Channels[0].Mean[0])
	assert.Equal(t, 1500.0, resp.Channels[0].Mean[1])
	assert.Equal(t, 1501.0, resp.Channels[0].Mean[2])
	assert.InDelta(t, 707.10678, resp.Channels[0].Std[0], 0.00001)
	assert.InDelta(t, 500.0, resp.Channels[0].SEM[0], 0.00001)
}

func TestERPAdjacentLargeOffsetsAcrossReadBudgets(t *testing.T) {
	// A one-sample budget forces two reads. A larger budget lets the planner
	// read both contiguous epochs in one call, with identical statistics.
	for _, tc := range []struct {
		name  string
		limit int
	}{{"split", 1}, {"merged", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			server := harness.NewHTTPHarness(t, httpapi.HTTPServerConfig{MaxQuerySamples: tc.limit})
			study := server.PostStudy(t, map[string]any{"channels": []map[string]any{{"channel_id": 0, "label": "Cz", "sample_rate": 1000, "data_type": domain.DataTypeFLOAT64}}})
			ctx := context.Background()
			_, err := server.Database.WriteContinuousBatch(ctx, study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeFLOAT64, Float64: []float64{1e9, 1e9 + 1}})
			require.NoError(t, err)
			require.NoError(t, server.Database.FlushMemTable(ctx, study.StudyID))
			require.NoError(t, server.Database.Events().AppendEvents(ctx, study.StudyID, []domain.Event{
				{Type: domain.EventTypeStimulus, Onset: 0, Code: "first"},
				{Type: domain.EventTypeStimulus, Onset: 1000, Code: "second"},
			}))
			rr := server.Request(t, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/erp?channels=0&pre_ms=0&post_ms=1", nil)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			var result application.ERPResult
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
			require.Len(t, result.Channels, 1)
			ch := result.Channels[0]
			require.Equal(t, 2, ch.Count)
			require.Equal(t, []float64{1e9 + 0.5}, ch.Mean)
			require.InDeltaSlice(t, []float64{math.Sqrt(0.5)}, ch.Std, 1e-12)
			require.InDeltaSlice(t, []float64{0.5}, ch.SEM, 1e-12)
		})
	}
}
