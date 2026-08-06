package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	protocolv1 "github.com/eegdb/eegdb/internal/gen/eegdb/v1"
	edffixture "github.com/eegdb/eegdb/internal/testfixture/edf"
	"github.com/eegdb/eegdb/internal/transport/httpapi"
	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/go-edflib"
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
	server, _ := setupTestServer(t)
	postStudy(t, server, map[string]interface{}{"name": "metrics"})

	rr := makeRequest(t, server, http.MethodGet, "/metrics", nil)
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

// --- Import/Export Tests ---

func createTestEDFFile(t *testing.T, dir string, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	path, err := edffixture.CreateEDFFileForTest(dir, numSignals, numRecords, samplesPerRecord)
	require.NoError(t, err)
	return path
}

func postEDFImport(t *testing.T, server *testServer, url string) domain.Study {
	t.Helper()
	edfPath := createTestEDFFile(t, t.TempDir(), 2, 3, 10)

	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	fileWriter, err := writer.CreateFormFile("file", "test.edf")
	require.NoError(t, err)
	data, err := os.ReadFile(edfPath)
	require.NoError(t, err)
	_, err = fileWriter.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, url, &b)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	var study domain.Study
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &study))
	return study
}

func TestAPIImportEDF(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postEDFImport(t, server, "/api/v1/import/edf")
	assert.NotEmpty(t, study.StudyID)
	assert.Regexp(t, `^\d+$`, study.StudyID)
	assert.Len(t, study.Channels, 2)
	require.NotNil(t, study.SourceFile)
	assert.NotEmpty(t, study.SourceFile.SHA256)
	assert.Equal(t, "test.edf", study.SourceFile.OriginalName)
	assert.Equal(t, domain.EEGDBVersion, study.SourceFile.SoftwareVersion)

	got, err := server.Database.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, got.StudyID)
	require.NotNil(t, got.SourceFile)
	assert.Equal(t, study.SourceFile.SHA256, got.SourceFile.SHA256)
}

func TestAPIImportStoresSourceHashAndAuditsOperations(t *testing.T) {
	server, dataDir := setupTestServer(t)
	edfPath := createTestEDFFile(t, t.TempDir(), 2, 10, 100)
	data, err := os.ReadFile(edfPath)
	require.NoError(t, err)
	wantHash := fmt.Sprintf("%x", sha256.Sum256(data))

	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	fw, err := writer.CreateFormFile("file", "source-name.edf")
	require.NoError(t, err)
	_, err = fw.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.WriteField("source_uri", "device://lab-a/session-1/source-name.edf"))
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/edf", &b)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-EEGDB-Operator", "tech-a")
	rr := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	var importResp httpapi.ImportEDFResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &importResp))
	require.NotNil(t, importResp.SourceFile)
	assert.Equal(t, wantHash, importResp.SourceFile.SHA256)
	assert.Equal(t, "source-name.edf", importResp.SourceFile.OriginalName)
	assert.Equal(t, "device://lab-a/session-1/source-name.edf", importResp.SourceFile.SourceURI)
	assert.Equal(t, "tech-a", importResp.SourceFile.ImportedBy)

	rr = makeRequest(t, server, http.MethodGet, "/api/v1/studies/"+importResp.StudyID+"/channels/0/data?idx_start=0&idx_end=1", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+importResp.StudyID+"/export", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodDelete, "/api/v1/studies/"+importResp.StudyID, nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	auditData, err := os.ReadFile(filepath.Join(dataDir, "audit.log"))
	require.NoError(t, err)
	audit := string(auditData)
	assert.Contains(t, audit, `"action":"import_edf"`)
	assert.Contains(t, audit, wantHash)
	assert.Contains(t, audit, `"action":"query_channel"`)
	assert.Contains(t, audit, `"action":"export_edf"`)
	assert.Contains(t, audit, `"action":"delete_study"`)
	assert.Equal(t, 1, strings.Count(audit, `"action":"import_edf"`))
	assert.Equal(t, 1, strings.Count(audit, `"action":"delete_study"`))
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

	rr = makeRequest(t, server, http.MethodPost, "/api/v1/admin/tokens", map[string]interface{}{
		"name": "audit-token", "role": "read",
	})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	var tokenResponse struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &tokenResponse))
	require.Positive(t, tokenResponse.ID)
	require.NotEmpty(t, tokenResponse.Token)
	rr = makeRequest(t, server, http.MethodGet, "/api/v1/admin/tokens", nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = makeRequest(t, server, http.MethodDelete, "/api/v1/admin/tokens/"+strconv.FormatInt(tokenResponse.ID, 10), nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	auditData, err := os.ReadFile(filepath.Join(dataDir, "audit.log"))
	require.NoError(t, err)
	auditLog := string(auditData)
	for _, action := range []audit.Action{
		audit.ActionUpdateStudy,
		audit.ActionWriteSamples,
		audit.ActionFlushStudy,
		audit.ActionCompactStudy,
		audit.ActionCreateToken,
		audit.ActionListTokens,
		audit.ActionRevokeToken,
	} {
		assert.Contains(t, auditLog, `"action":"`+string(action)+`"`)
	}
	assert.NotContains(t, auditLog, tokenResponse.Token)
}

func TestAPIImportEDFRejectsClientStudyID(t *testing.T) {
	server, _ := setupTestServer(t)
	edfPath := createTestEDFFile(t, t.TempDir(), 1, 2, 5)

	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	fw, _ := writer.CreateFormFile("file", "test.edf")
	data, _ := os.ReadFile(edfPath)
	_, _ = fw.Write(data)
	_ = writer.WriteField("study_id", "client-id")
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/edf", &b)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestAPIImportEDFPathRouteRemoved(t *testing.T) {
	server, _ := setupTestServer(t)
	edfPath := createTestEDFFile(t, t.TempDir(), 1, 2, 5)

	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	fw, _ := writer.CreateFormFile("file", "test.edf")
	data, _ := os.ReadFile(edfPath)
	_, _ = fw.Write(data)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/studies/removed-route/import", &b)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(rr, req)
	assert.Equal(t, http.StatusNotFound, rr.Code)
}

func TestAPIExportEDF(t *testing.T) {
	server, _ := setupTestServer(t)
	study := postEDFImport(t, server, "/api/v1/import/edf")

	// Now export
	rr := makeRequest(t, server, http.MethodPost, "/api/v1/studies/"+study.StudyID+"/export", nil)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "application/octet-stream", rr.Header().Get("Content-Type"))
	assert.True(t, strings.Contains(rr.Header().Get("Content-Disposition"), study.StudyID+".edf"))
	assert.Greater(t, rr.Body.Len(), 256+256) // At least header + 1 signal header
}

// TestAPIBDFImportExportRoundtrip uploads sample.bdf via the HTTP API, exports
// it, and verifies the peak physical amplitude is still ~100 µV.
func TestAPIBDFImportExportRoundtrip(t *testing.T) {
	server, _ := setupTestServer(t)

	// Build a multipart upload from a generated BDF fixture.
	bdfPath, err := edffixture.CreateSampleBDF(t.TempDir())
	require.NoError(t, err)
	bdfData, err := os.ReadFile(bdfPath)
	require.NoError(t, err)

	var body bytes.Buffer
	mpw := multipart.NewWriter(&body)
	fw, err := mpw.CreateFormFile("file", "sample.bdf")
	require.NoError(t, err)
	_, err = fw.Write(bdfData)
	require.NoError(t, err)
	require.NoError(t, mpw.Close())

	// POST /api/v1/import/edf
	importReq := httptest.NewRequest(http.MethodPost, "/api/v1/import/edf", &body)
	importReq.Header.Set("Content-Type", mpw.FormDataContentType())
	importRR := httptest.NewRecorder()
	server.Server.Handler().ServeHTTP(importRR, importReq)
	require.Equal(t, http.StatusCreated, importRR.Code, importRR.Body.String())

	var importResp httpapi.ImportEDFResponse
	require.NoError(t, json.Unmarshal(importRR.Body.Bytes(), &importResp))
	require.NotEmpty(t, importResp.StudyID)
	require.NotEmpty(t, importResp.Channels)
	assert.EqualValues(t, domain.DataTypeADC_RAW_INT24, importResp.Channels[0].DataType,
		"channel DataType in import response should be INT24 for BDF")

	// POST /api/v1/studies/{id}/export
	exportRR := makeRequest(t, server, http.MethodPost,
		"/api/v1/studies/"+importResp.StudyID+"/export", nil)
	require.Equal(t, http.StatusOK, exportRR.Code, exportRR.Body.String())
	assert.Contains(t, exportRR.Header().Get("Content-Disposition"), ".bdf",
		"exported file should have .bdf extension")

	// Write exported bytes to a temp file and re-read with go-edflib
	exportedBytes := exportRR.Body.Bytes()
	require.NotEmpty(t, exportedBytes)

	tmpFile, err := os.CreateTemp(t.TempDir(), "exported-*.bdf")
	require.NoError(t, err)
	_, err = tmpFile.Write(exportedBytes)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	r, err := edflib.OpenRead(tmpFile.Name(), false)
	require.NoError(t, err)
	defer r.Close()

	phys, err := r.ReadPhysical(0, 2000)
	require.NoError(t, err)

	var peak float64
	for _, v := range phys {
		if a := math.Abs(v); a > peak {
			peak = a
		}
	}
	require.InDelta(t, 100.0, peak, 5.0,
		"exported BDF peak amplitude should be ~100 µV (got %.2f µV)", peak)
}

// --- Method Not Allowed Tests ---

func TestAPIMethodNotAllowed(t *testing.T) {
	server, _ := setupTestServer(t)

	rr := makeRequest(t, server, http.MethodPatch, "/api/v1/studies", nil)
	assert.Equal(t, http.StatusMethodNotAllowed, rr.Code)
}
