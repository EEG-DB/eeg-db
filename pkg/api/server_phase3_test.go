package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIPhysicalQuery(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "phys",
		"channels": []common.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -500, PhysicalMax: 500},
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
		"channels": []common.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
			{ChannelID: 1, Label: "F4", DataType: common.DataTypeADC_RAW_INT16, SampleRate: 512},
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
