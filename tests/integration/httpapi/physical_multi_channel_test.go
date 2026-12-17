package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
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

func TestBatchAndSingleChannelResultsAgreeAfterFlush(t *testing.T) {
	server, _ := setupTestServer(t)
	channels := make([]domain.ChannelDef, 4)
	for i := range channels {
		channels[i] = domain.ChannelDef{ChannelID: uint16(i), Label: []string{"C3", "C4", "M1", "M2"}[i], DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256, PhysicalMin: -500, PhysicalMax: 500}
	}
	study := postStudy(t, server, map[string]interface{}{"name": "batch", "channels": channels})
	ctx := context.Background()
	for i := range channels {
		x := make([]int16, 1024)
		for j := range x {
			x[j] = int16((j*173+i*19)%1000 - 500)
		}
		_, err := server.Database.WriteContinuousBatch(ctx, study.StudyID, uint16(i), 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: x})
		require.NoError(t, err)
	}
	require.NoError(t, server.Database.FlushMemTable(ctx, study.StudyID))
	base := "/api/v1/studies/" + study.StudyID + "/channels/"
	for _, suffix := range []string{"", "&physical=true", "&reference=2,3"} {
		q := "idx_start=117&idx_end=917" + suffix
		rr := makeRequest(t, server, http.MethodGet, base+"data?ids=1,0,2&"+q, nil)
		require.Equal(t, http.StatusOK, rr.Code)
		var result struct {
			Channels []map[string]any `json:"channels"`
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		require.Len(t, result.Channels, 3)
		for i, id := range []string{"1", "0", "2"} {
			one := makeRequest(t, server, http.MethodGet, base+id+"/data?"+q, nil)
			require.Equal(t, http.StatusOK, one.Code)
			var want map[string]any
			require.NoError(t, json.Unmarshal(one.Body.Bytes(), &want))
			for _, key := range []string{"channel_id", "data_type", "unit", "sample_count", "samples", "references"} {
				require.Equal(t, want[key], result.Channels[i][key], "%s %s", suffix, key)
			}
		}
	}
}
