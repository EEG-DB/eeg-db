package httpapi_test

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	harness "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/stretchr/testify/require"
)

func TestRejectNonfiniteJSON(t *testing.T) {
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
	_, err = h.Database.WriteContinuousBatch(ctx, id, 1, 0, domain.SampleBatch{
		DataType: domain.DataTypeFLOAT64, Float64: []float64{1, math.NaN(), 3},
	})
	require.NoError(t, err)
	require.NoError(t, h.Database.FlushMemTable(ctx, id))
	for _, tc := range []struct {
		name, suffix string
	}{
		{"NaN", "/channels/1/data?idx_start=0&idx_end=3"},
		{"NaNMulti", "/channels/data?ids=0,1&idx_end=3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.Request(t, "GET", path+tc.suffix, nil)
			require.Equal(t, 422, rr.Code)
			require.True(t, json.Valid(rr.Body.Bytes()))
			require.Contains(t, rr.Body.String(), "NaN")
		})
	}
}
