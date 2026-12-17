package httpapi_test

import (
	"context"
	"encoding/json"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage"
	harness "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/stretchr/testify/require"
)

func TestChannelQueryLimits(t *testing.T) {
	h := harness.NewHTTPHarness(t, httpapi.HTTPServerConfig{MaxQuerySamples: 3})
	study := h.PostStudy(t, map[string]any{"name": "review", "channels": []map[string]any{{"channel_id": 0, "sample_rate": 1000}}})
	ctx := context.Background()
	id := study.StudyID
	_, err := h.Database.WriteContinuousBatch(ctx, id, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2, 3, 4, 5, 6}})
	require.NoError(t, err)
	require.NoError(t, h.Database.FlushMemTable(ctx, id))
	path := "/api/v1/studies/" + id + "/channels/0/data?"
	for _, bounds := range []string{"idx_start=0&idx_end=6", "start=0&end=6000", "idx_start=0", "start=0"} {
		rr := h.Request(t, "GET", path+bounds, nil)
		require.Equal(t, 413, rr.Code, rr.Body.String())
		rr = h.Request(t, "GET", path+bounds+"&downsample=2", nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var result struct{ Samples []int16 }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		require.Len(t, result.Samples, 3)
	}
}
