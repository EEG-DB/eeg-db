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

func TestAPIPhysicalQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "phys",
		"channels": []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -500, PhysicalMax: 500},
		},
	})
	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/0/data", map[string]interface{}{
		"sample_index": uint64(0),
		"value":        int16(0),
	})
	require.Equal(t, http.StatusOK, rr.Code)
	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/channels/0/data?physical=1", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "physical", resp["data_type"])
}

func TestAPIMultiChannelQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "multi",
		"channels": []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
			{ChannelID: 1, Label: "F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})
	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/0/data", map[string]interface{}{
		"sample_index": uint64(0), "value": int16(1),
	})
	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/1/data", map[string]interface{}{
		"sample_index": uint64(0), "value": int16(2),
	})
	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/channels/data?ids=0,1", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	channels, ok := resp["channels"].([]interface{})
	require.True(t, ok)
	assert.Len(t, channels, 2)
}

func TestAPIMultiChannelQuerySupportsTypedChannels(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "multi typed",
		"channels": []domain.ChannelDef{
			{ChannelID: 0, Label: "F32", DataType: domain.DataTypeFLOAT32, SampleRate: 100},
			{ChannelID: 1, Label: "I64", DataType: domain.DataTypeINT64, SampleRate: 100},
		},
	})
	_, err := server.Database.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeFLOAT32, Float32: []float32{1.5, 2.5},
	})
	require.NoError(t, err)
	_, err = server.Database.WriteContinuousBatch(context.Background(), study.StudyID, 1, 0, domain.SampleBatch{
		DataType: domain.DataTypeINT64, Int64: []int64{3, 4},
	})
	require.NoError(t, err)

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/data?ids=0,1&idx_start=0&idx_end=2", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var response struct {
		Channels []struct {
			DataType string `json:"data_type"`
			Samples  []any  `json:"samples"`
		} `json:"channels"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
	require.Len(t, response.Channels, 2)
	assert.Equal(t, "float32", response.Channels[0].DataType)
	assert.Equal(t, "int64", response.Channels[1].DataType)
	assert.Len(t, response.Channels[0].Samples, 2)
	assert.Len(t, response.Channels[1].Samples, 2)
}

func TestAPIQueryChannelRereference(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "reref",
		"channels": []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"},
			{ChannelID: 1, Label: "M1", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"},
		},
	})
	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/0/data", map[string]interface{}{
		"sample_index": uint64(0), "value": int16(100),
	})
	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/1/data", map[string]interface{}{
		"sample_index": uint64(0), "value": int16(25),
	})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+study.StudyID+"/channels/0/data?reference=1&idx_start=0&idx_end=1", nil)
	require.Equal(t, http.StatusOK, rr.Code)
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "rereferenced", resp["data_type"])
	samples, ok := resp["samples"].([]interface{})
	require.True(t, ok)
	require.Len(t, samples, 1)
	assert.InDelta(t, 75, samples[0].(float64), 0.01)
}
