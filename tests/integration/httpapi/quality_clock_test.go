package httpapi_test

import (
	"context"
	"encoding/json"
	"testing"

	harness "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func TestQualitySampleClock(t *testing.T) {
	h := harness.NewHTTPHarness(t, httpapi.HTTPServerConfig{})
	study := h.PostStudy(t, map[string]any{"name": "review", "channels": []map[string]any{
		{"channel_id": 0, "sample_rate": 1000},
		{"channel_id": 1, "sample_rate": 1000, "data_type": domain.DataTypeFLOAT64},
	}})
	ctx := context.Background()
	id := study.StudyID
	path := "/api/v1/studies/" + id
	_, err := h.Database.WriteContinuousBatch(ctx, id, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2, 3, 4, 5, 6},
	})
	require.NoError(t, err)
	require.NoError(t, h.Database.FlushMemTable(ctx, id))
	rr := h.Request(t, "POST", path+"/quality", map[string]any{
		"channel_id": 0, "start_index": 1, "end_index": 3,
		"type": domain.QualityTypeFlatline, "severity": domain.QualitySeverityUnusable,
	})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	for _, tc := range []struct {
		name, suffix string
		want         int
	}{
		{"Index", "/channels/0/data?idx_start=1&idx_end=3&quality_filter=exclude_unusable", 400},
		{"Time", "/channels/0/data?start=1000&end=3000&quality_filter=exclude_unusable", 400},
		{"OpenFiltered", "/channels/0/data?idx_start=1&quality_filter=exclude_unusable", 400},
		{"Open", "/channels/0/data?idx_start=1", 200},
		{"Downsample", "/channels/0/data?idx_start=1&idx_end=3&quality_filter=exclude_unusable&downsample=2", 400},
		{"OpenTime", "/channels/0/data?start=1000&quality_filter=exclude_unusable", 400},
		{"NoOverlap", "/quality?channel=0&start=3000", 200},
		{"Reference", "/channels/0/data?reference=0&quality_filter=exclude_unusable", 400},
		{"UnsupportedType", "/channels/1/data?quality_filter=exclude_unusable", 400},
		{"Marks", "/quality?channel=0&start=1000&end=3000", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.Request(t, "GET", path+tc.suffix, nil)
			require.Equal(t, tc.want, rr.Code, rr.Body.String())
			require.True(t, json.Valid(rr.Body.Bytes()), "expected a JSON response")
			if tc.name == "Marks" || tc.name == "NoOverlap" {
				var q struct{ Count int }
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &q))
				require.Equal(t, tc.name == "Marks", q.Count == 1)
			}
		})
	}
	rr = h.Request(t, "POST", path+"/quality", map[string]any{
		"channel_id": 0, "start_time_us": 3001, "end_time_us": 4999,
		"type": domain.QualityTypeSpike, "severity": domain.QualitySeverityUnusable,
	})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	rr = h.Request(t, "GET", path+"/quality?channel=0&idx_start=4&idx_end=5", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "spike")
}
