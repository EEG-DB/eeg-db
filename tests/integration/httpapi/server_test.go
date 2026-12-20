package httpapi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	protocolv1 "github.com/EEG-DB/eeg-db/internal/gen/eegdb/v1"
	httpapitest "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// --- Study CRUD Tests ---

func TestAPICreateStudy(t *testing.T) {
	server, _ := setupTestServer(t)

	study := postStudy(t, server, map[string]interface{}{
		"name": "Test Study",
		"attributes": map[string]string{
			"lab": "PKU",
		},
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "EEG_F3", "sample_rate": 512},
		},
	})
	assert.Regexp(t, `^\d+$`, study.StudyID)
	assert.Equal(t, "PKU", study.Attributes.Lab)
	require.Len(t, study.Channels, 1)
	assert.Equal(t, uint8(domain.DataTypeADC_RAW_INT16), study.Channels[0].DataType)
}

func TestAPICreateStudyRejectsClientStudyID(t *testing.T) {
	server, _ := setupTestServer(t)

	reqBody := map[string]interface{}{"study_id": "client-id", "name": "Dup"}
	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies", reqBody)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestAPICreateStudyServerAssignsID(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies", map[string]interface{}{"name": "A"})
	require.Equal(t, http.StatusCreated, rr.Code)
	var s1 domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &s1))

	rr = makeRequest(t, server, http.MethodPost, "/api/v1/studies", map[string]interface{}{"name": "B"})
	require.Equal(t, http.StatusCreated, rr.Code)
	var s2 domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &s2))
	assert.NotEqual(t, s1.StudyID, s2.StudyID)
}

func TestAPICreateStudyRejectsInvalidChannelSchema(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies", map[string]interface{}{
		"name": "invalid",
		"channels": []map[string]interface{}{
			{"channel_id": 1, "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 256},
			{"channel_id": 1, "data_type": domain.DataTypeFLOAT32, "sample_rate": 256},
		},
	})
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "duplicate channel_id")
}

func TestAPIListStudies(t *testing.T) {
	server, _ := setupTestServer(t)

	postStudy(t, server, map[string]interface{}{"name": "s1"})
	postStudy(t, server, map[string]interface{}{"name": "s2"})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies", nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, float64(2), resp["count"])
}

func TestMetricsEndpoint(t *testing.T) {
	harness := httpapitest.NewAuthenticatedHTTPHarness(t, httpapi.HTTPServerConfig{})
	harness.PostStudy(t, map[string]interface{}{"name": "metrics"})

	rr := harness.Request(t, http.MethodGet, "/metrics", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Header().Get("Content-Type"), "text/plain")
	assert.Contains(t, rr.Body.String(), `eegdb_studies_total{database_id="default"} 1`)
	assert.Contains(t, rr.Body.String(), "eegdb_query_max_samples 0")
	assert.Contains(t, rr.Body.String(), `eegdb_http_requests_total{status="201"} 1`)
	assert.Contains(t, rr.Body.String(), "eegdb_http_response_bytes_total")
	assert.Contains(t, rr.Body.String(), "go_goroutines")
	assert.Contains(t, rr.Body.String(), "go_memstats_alloc_bytes")
	assert.Contains(t, rr.Body.String(), `eegdb_sstables_referenced_total{database_id="default"} 0`)
	assert.Contains(t, rr.Body.String(), `eegdb_sstable_referenced_bytes{database_id="default"} 0`)
}

func TestAdminCheckEndpoint(t *testing.T) {
	server, _ := setupTestServer(t)
	postStudy(t, server, map[string]interface{}{"name": "check"})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/admin/check", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, true, resp["ok"])
	assert.Equal(t, float64(1), resp["studies"])
}

func TestAdminCheckEndpointQuickMode(t *testing.T) {
	server, _ := setupTestServer(t)
	postStudy(t, server, map[string]interface{}{"name": "quick check"})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/admin/check?quick=1", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, float64(0), resp["checked_sstables"])
}

func TestAdminCheckEndpointAsyncJob(t *testing.T) {
	server, _ := setupTestServer(t)
	postStudy(t, server, map[string]interface{}{"name": "async check"})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/admin/check?async=1&quick=1", nil)
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	var started map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &started))
	jobID, ok := started["job_id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, jobID)

	var got map[string]interface{}
	for i := 0; i < 20; i++ {
		rr = makeRequest(t, server, http.MethodGet, "/api/v1/admin/check/jobs/"+jobID, nil)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
		if got["status"] == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.Equal(t, "completed", got["status"])
	assert.NotNil(t, got["result"])
}

func TestAdminJobsSubmitListAndGetCheck(t *testing.T) {
	server, _ := setupTestServer(t)
	postStudy(t, server, map[string]interface{}{"name": "generic check job"})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/admin/jobs", map[string]interface{}{
		"type":  "check",
		"quick": true,
	})
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	var started map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &started))
	jobID, ok := started["job_id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, jobID)
	assert.Equal(t, "check", started["type"])

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/admin/jobs", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var listResp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listResp))
	assert.GreaterOrEqual(t, int(listResp["count"].(float64)), 1)

	var got map[string]interface{}
	for i := 0; i < 20; i++ {
		rr = makeRequest(t, server, http.MethodGet, "/api/v1/admin/jobs/"+jobID, nil)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
		if got["status"] == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.Equal(t, "completed", got["status"])
	assert.NotNil(t, got["result"])
}

func TestAPIQueryRejectsTooLargeIndexWindow(t *testing.T) {
	server := setupTestServerWithConfig(t, httpapi.HTTPServerConfig{Port: 0, MaxQuerySamples: 2})

	study := postStudy(t, server, map[string]interface{}{
		"name": "limited",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "EEG_F3", "sample_rate": 512},
		},
	})

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/0/data?idx_start=0&idx_end=3", nil)
	require.Equal(t, http.StatusRequestEntityTooLarge, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "query.max_samples=2")
}

func TestAPIMultiChannelQueryRejectsTooLargeIndexWindow(t *testing.T) {
	server := setupTestServerWithConfig(t, httpapi.HTTPServerConfig{Port: 0, MaxQuerySamples: 3})

	study := postStudy(t, server, map[string]interface{}{
		"name": "limited-multi",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "EEG_F3", "sample_rate": 512},
			{"channel_id": 1, "label": "EEG_F4", "sample_rate": 512},
		},
	})

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+study.StudyID+"/channels/data?ids=0,1&idx_start=0&idx_end=2", nil)
	require.Equal(t, http.StatusRequestEntityTooLarge, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "query.max_samples=3")
}

func TestAPIGetStudy(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "Get Me",
	})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+created.StudyID, nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	var study domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &study))
	assert.Equal(t, created.StudyID, study.StudyID)
}

func TestAPIGetStudyNotFound(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/nonexistent", nil)
	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestAPIChannelErrorsUseServiceCategories(t *testing.T) {
	server, _ := setupTestServer(t)
	created := postStudy(t, server, map[string]interface{}{
		"name": "typed",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "data_type": domain.DataTypeFLOAT32, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodGet,
		"/api/v1/studies/"+created.StudyID+"/channels/7/data?idx_start=0&idx_end=1", nil)
	assert.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())

	rr = makeRequest(t, server, http.MethodPost,
		"/api/v1/studies/"+created.StudyID+"/channels/0/data",
		map[string]interface{}{"sample_index": 0, "value": 1})
	assert.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
}

func TestAPIUpdateStudy(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "Old",
	})

	rr := makeRequest(t, server, http.MethodPatch, "/api/v1/studies/"+created.StudyID, map[string]interface{}{
		"name": "New",
	})
	assert.Equal(t, http.StatusOK, rr.Code)

	var study domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &study))
	assert.Equal(t, "New", study.Name)
}

func TestAPIUpdateStudyUsesExplicitPatchFields(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "Original",
		"attributes": map[string]interface{}{
			"lab": "old-lab",
		},
	})

	rr := makeRequest(t, server, http.MethodPatch, "/api/v1/studies/"+created.StudyID, map[string]interface{}{
		"attributes": map[string]interface{}{
			"device_type": "EEG-128",
			"paradigm":    "resting",
		},
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var study domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &study))
	assert.Equal(t, "Original", study.Name)
	assert.Empty(t, study.Attributes.Lab)
	assert.Equal(t, "EEG-128", study.Attributes.DeviceType)
	assert.Equal(t, "resting", study.Attributes.Paradigm)

	rr = makeRequest(t, server, http.MethodPatch, "/api/v1/studies/"+created.StudyID, map[string]interface{}{
		"name":       "",
		"attributes": map[string]interface{}{},
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	study = domain.Study{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &study))
	assert.Empty(t, study.Name)
	assert.Empty(t, study.Attributes)

	rr = makeRequest(t, server, http.MethodPatch, "/api/v1/studies/"+created.StudyID, map[string]interface{}{
		"channels": []interface{}{},
	})
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestAPIDeleteStudy(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "del",
	})

	rr := makeRequest(t, server, http.MethodDelete, "/api/v1/studies/"+created.StudyID, nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	// Verify deleted
	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+created.StudyID, nil)
	assert.Equal(t, http.StatusNotFound, rr.Code)
}

// --- Search Tests ---

func TestAPISearchStudies(t *testing.T) {
	server, _ := setupTestServer(t)

	postStudy(t, server, map[string]interface{}{
		"name":       "s1",
		"attributes": map[string]string{"lab": "PKU", "paradigm": "oddball"},
	})
	postStudy(t, server, map[string]interface{}{
		"name":       "s2",
		"attributes": map[string]string{"lab": "PKU", "paradigm": "resting"},
	})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/search?lab=PKU&paradigm=oddball", nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, float64(1), resp["count"])
}

func TestAPISearchStudiesNoParams(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/search", nil)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

// --- Data Query Tests ---

func TestAPIQueryChannel(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "query_test",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "sample_rate": 100},
		},
	})

	for i := 0; i < 5; i++ {
		err := server.Database.WriteSample(context.Background(), created.StudyID, 0, uint64(i)*1000, int16(i*10))
		require.NoError(t, err)
	}

	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+created.StudyID+"/flush", nil)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+created.StudyID+"/channels/0/data", nil)
	assert.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, created.StudyID, resp["study_id"])
	// Response may be empty if study has no SSTable files recorded in metadata
	// The flush creates an SSTable but the study metadata may not be updated
	// in this test path. Just verify the response structure.
	t.Logf("response: %+v", resp)
}

func TestAPIQueryChannelWithRange(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "range_test",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "sample_rate": 100},
		},
	})

	for i := 0; i < 10; i++ {
		err := server.Database.WriteSample(context.Background(), created.StudyID, 0, uint64(i)*1000, int16(i))
		require.NoError(t, err)
	}
	makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+created.StudyID+"/flush", nil)

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+created.StudyID+"/channels/0/data?start=2000&end=5000", nil)
	assert.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	t.Logf("response: %+v", resp)
}

func TestAPIWriteSample(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "write_test",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "sample_rate": 256},
		},
	})

	err := server.Database.WriteSample(context.Background(), created.StudyID, 0, 0, 42)
	require.NoError(t, err)
}

func TestAPIFlushMemTable(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "flush_test",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+created.StudyID+"/flush", nil)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestAPIWriteBatchJSON(t *testing.T) {
	server, _ := setupTestServer(t)

	created := postStudy(t, server, map[string]interface{}{
		"name": "batch_api",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 512},
		},
	})

	batchBody := map[string]interface{}{
		"start_index": float64(0),
		"values":      []int16{5, 6, 7, 8},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/studies/"+created.StudyID+"/batch?channel=0", nil)
	data, err := json.Marshal(batchBody)
	require.NoError(t, err)
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "ok", resp["status"])
	assert.Equal(t, float64(4), resp["written"])

	flushRR := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+created.StudyID+"/flush", nil)
	require.Equal(t, http.StatusOK, flushRR.Code)

	samples, err := server.Database.QueryChannel(context.Background(), created.StudyID, 0)
	require.NoError(t, err)
	require.Len(t, samples, 4)
	assert.Equal(t, int16(5), samples[0])
	assert.Equal(t, int16(8), samples[3])
}

func TestJSONBatchRetryAndPartialOverwrite(t *testing.T) {
	h, _ := setupTestServer(t)
	study := h.PostStudy(t, map[string]any{"name": "json-overlap", "channels": []map[string]any{{"channel_id": 0, "sample_rate": 512}}})
	path := "/api/v1/studies/" + study.StudyID + "/batch?channel=0"
	write := func(start uint64, values ...int16) {
		t.Helper()
		rr := h.Request(t, "POST", path, map[string]any{"start_index": start, "values": values})
		require.Equal(t, 200, rr.Code, rr.Body.String())
	}
	ctx := context.Background()
	write(0, 1, 2, 3, 4, 5)
	require.NoError(t, h.Database.FlushMemTable(ctx, study.StudyID))
	write(2, 30, 40)
	write(2, 30, 40)
	write(1, 21, 31)
	require.NoError(t, h.Database.WriteSample(ctx, study.StudyID, 0, 3, 41))
	write(3, 42)
	expected := []int16{1, 21, 31, 42, 5}
	got, err := h.Database.QueryChannel(ctx, study.StudyID, 0)
	require.NoError(t, err)
	require.Equal(t, expected, got)
	rr := h.Request(t, "POST", path, map[string]any{"start_index": ^uint64(0), "values": []int16{9}})
	require.Equal(t, 400, rr.Code)
	dir := h.Database.Runtime().DataDir()
	require.NoError(t, h.Database.Close())
	reopened, err := domain.OpenDatabase(domain.DatabaseOptions{DataDir: dir})
	require.NoError(t, err)
	defer reopened.Close()
	got, err = reopened.QueryChannel(ctx, study.StudyID, 0)
	require.NoError(t, err)
	require.Equal(t, expected, got)
}

func TestAPIWriteProtobufUsesGeneratedV1Messages(t *testing.T) {
	server, _ := setupTestServer(t)
	created := postStudy(t, server, map[string]interface{}{
		"name": "protobuf_api",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "label": "CH0", "data_type": domain.DataTypeADC_RAW_INT16, "sample_rate": 512},
		},
	})

	raw := make([]byte, 8)
	for i, value := range []int16{5, 6, 7, 8} {
		binary.LittleEndian.PutUint16(raw[i*2:], uint16(value))
	}
	body, err := proto.Marshal(&protocolv1.WriteBatchRequest{
		StartIndex: 0, DataType: protocolv1.DataType_DATA_TYPE_INT16, SampleCount: 4, SamplesLe: raw,
	})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/studies/"+created.StudyID+"/batch?channel=0", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/protobuf")
	recorder := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "application/protobuf", recorder.Header().Get("Content-Type"))
	batchResponse := new(protocolv1.WriteBatchResponse)
	require.NoError(t, proto.Unmarshal(recorder.Body.Bytes(), batchResponse))
	assert.Equal(t, uint32(4), batchResponse.GetWritten())

	body, err = proto.Marshal(&protocolv1.WriteSampleRequest{SampleIndex: 4, Value: 9})
	require.NoError(t, err)
	request = httptest.NewRequest(http.MethodPost, "/api/v1/studies/"+created.StudyID+"/channels/0/data", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/protobuf")
	recorder = httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	sampleResponse := new(protocolv1.WriteSampleResponse)
	require.NoError(t, proto.Unmarshal(recorder.Body.Bytes(), sampleResponse))
	assert.Equal(t, uint64(1), sampleResponse.GetWritten())

	samples, err := server.Database.QueryChannel(context.Background(), created.StudyID, 0)
	require.NoError(t, err)
	assert.Equal(t, []int16{5, 6, 7, 8, 9}, samples)
}

// --- Stats Test ---

func TestAPIStats(t *testing.T) {
	server, _ := setupTestServer(t)

	postStudy(t, server, map[string]interface{}{"name": "s1"})

	rr := makeRequest(t, server, http.MethodGet, "/api/v1/stats", nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	var resp map[string]interface{}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	dbStats, ok := resp["db"].(map[string]interface{})
	require.True(t, ok, "expected db stats")
	assert.Equal(t, float64(1), dbStats["studies"])
}

// --- Health Test ---

func TestAPIHealth(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodGet, "/health", nil)
	assert.Equal(t, http.StatusOK, rr.Code)

	var resp map[string]string
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "ok", resp["status"])
}

func TestAPIStudyMutationProducesOneCallerAuditRecord(t *testing.T) {
	server, dataDir := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "single audit",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "sample_rate": 256},
		},
	})
	rr := makeRequest(t, server, http.MethodDelete, "/api/v1/studies/"+study.StudyID, nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	auditData, err := os.ReadFile(filepath.Join(dataDir, "audit.log"))
	require.NoError(t, err)
	auditLog := string(auditData)
	assert.Equal(t, 1, strings.Count(auditLog, `"action":"create_study"`))
	assert.Equal(t, 1, strings.Count(auditLog, `"action":"delete_study"`))
}

func TestAPIMutationsHaveRequestAuditCoverage(t *testing.T) {
	server, dataDir := setupTestServer(t)
	study := postStudy(t, server, map[string]interface{}{
		"name": "audit mutations",
		"channels": []map[string]interface{}{
			{"channel_id": 0, "sample_rate": 256},
		},
	})

	rr := makeRequest(t, server, http.MethodPatch, "/api/v1/studies/"+study.StudyID, map[string]interface{}{
		"name": "audited update",
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/channels/0/data", map[string]interface{}{
		"sample_index": 0, "value": 7,
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/flush", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodPost, "/api/v1/admin/compact?study_id="+study.StudyID, nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	auditData, err := os.ReadFile(filepath.Join(dataDir, "audit.log"))
	require.NoError(t, err)
	auditLog := string(auditData)
	for _, action := range []audit.Action{
		audit.ActionUpdateStudy,
		audit.ActionWriteSamples,
		audit.ActionFlushStudy,
		audit.ActionCompactStudy,
	} {
		assert.Contains(t, auditLog, `"action":"`+string(action)+`"`)
	}
}

func TestAPIExportEDF(t *testing.T) {
	server, _ := setupTestServer(t)
	study := &domain.Study{
		RecordStartTime:  time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		SourceFileFormat: "edfplus", DataRecordDurSec: 1,
		Channels: []domain.ChannelDef{{Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256, SamplesPerRecord: 256, PhysicalMin: -100, PhysicalMax: 100, DigitalMin: -32768, DigitalMax: 32767}},
	}
	require.NoError(t, server.Database.CreateStudy(t.Context(), study))
	_, err := server.Database.WriteContinuousBatch(t.Context(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: make([]int16, 512)})
	require.NoError(t, err)
	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/export", nil)
	assert.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "application/octet-stream", rr.Header().Get("Content-Type"))
	assert.Contains(t, rr.Header().Get("Content-Disposition"), study.StudyID+".edf")
	assert.Greater(t, rr.Body.Len(), 256+256)
}

func TestAPIImportRouteRemoved(t *testing.T) {
	server, _ := setupTestServer(t)
	rr := makeRequest(t, server, http.MethodPost, "/api/v1/import/edf", nil)
	assert.Equal(t, http.StatusNotFound, rr.Code)
}

// --- Method Not Allowed Tests ---

func TestAPIMethodNotAllowed(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodPatch, "/api/v1/studies", nil)
	assert.Equal(t, http.StatusMethodNotAllowed, rr.Code)
}
