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

func TestAPIDownsampleQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "F3", "sample_rate": 512, "data_type": 1},
		},
	})

	values := make([]int16, 512)
	for i := range values {
		values[i] = int16(i)
	}
	_, err := server.Database.WriteSampleBatch(context.Background(), study.StudyID, 0, makeIndices(512), values)
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/0/data?downsample=8&method=mean", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, float64(64), resp["sample_count"])
	assert.Equal(t, float64(8), resp["downsample_factor"])
}

func TestAPIQueryEvents(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{})
	require.NoError(t, server.Database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeMarker, Onset: 100, Code: "A"},
		{Type: domain.EventTypeMarker, Onset: 200, Code: "B"},
	}))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/events?start=150", nil)
	require.Equal(t, http.StatusOK, rr.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, float64(1), resp["count"])
}

func TestAPIWriteEventsWithSchema(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{})
	body := map[string]interface{}{
		"events": []map[string]interface{}{
			{"type": "stimulus", "onset_us": 1000, "channel_id": 65535, "code": "target", "trial_id": "t1", "source": "bids", "confidence": 0.95, "attributes": map[string]string{"condition": "rare"}},
			{"type": "response", "onset_us": 1500, "channel_id": 65535, "code": "button_left", "trial_id": "t1", "source": "bids"},
		},
	}

	rr := makeRequest(t, server, http.MethodPost,
		"/api/v1/studies/"+study.StudyID+"/events", body)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/events?type=stimulus&trial_id=t1&source=bids", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp struct {
		Count  int            `json:"count"`
		Events []domain.Event `json:"events"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Equal(t, 1, resp.Count)
	require.Len(t, resp.Events, 1)
	assert.Equal(t, domain.EventTypeStimulus, resp.Events[0].Type)
	assert.Equal(t, "rare", resp.Events[0].Attributes["condition"])
}

func TestAPIExportChannelArrow(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "F3", "sample_rate": 512, "data_type": 1},
		},
	})
	require.NoError(t, server.Database.WriteSample(context.Background(), study.StudyID, 0, 0, 42))
	require.NoError(t, server.Database.FlushMemTable(context.Background(), study.StudyID))

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/0/arrow", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	assert.Contains(t, rr.Header().Get("Content-Type"), "arrow")
	assert.NotEmpty(t, rr.Body.Bytes())
}
