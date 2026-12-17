package httpapi_test

import (
	"testing"

	harness "github.com/EEG-DB/eeg-db/internal/testutil/httpapi"
	"github.com/EEG-DB/eeg-db/internal/transport/httpapi"
	"github.com/stretchr/testify/require"
)

func TestMissingSignalResources(t *testing.T) {
	h := harness.NewHTTPHarness(t, httpapi.HTTPServerConfig{})
	study := h.PostStudy(t, map[string]any{"name": "review", "channels": []map[string]any{
		{"channel_id": 0, "sample_rate": 1000},
	}})
	path := "/api/v1/studies/" + study.StudyID
	for _, tc := range []struct {
		name, suffix string
		want         int
	}{
		{"MissingOpen", "/channels/data?ids=3", 404},
		{"MissingBounded", "/channels/data?ids=3&idx_end=3", 404},
		{"MissingReference", "/channels/data?ids=0&reference=3", 404},
		{"MissingEpochChannel", "/epochs?channels=3&pre_ms=0&post_ms=5", 404},
		{"MissingERPReference", "/erp?reference=3&pre_ms=0&post_ms=5", 404},
		{"MissingPSDReference", "/psd?reference=3&idx_end=100", 404},
		{"InsufficientSamples", "/psd?idx_end=1", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.Request(t, "GET", path+tc.suffix, nil)
			require.Equal(t, tc.want, rr.Code, rr.Body.String())
		})
	}
	for _, suffix := range []string{"/erp?pre_ms=0&post_ms=5", "/epochs?pre_ms=0&post_ms=5", "/psd?idx_end=100"} {
		t.Run("Missing"+suffix, func(t *testing.T) {
			rr := h.Request(t, "GET", "/api/v1/studies/90000001"+suffix, nil)
			t.Logf("missing %s => %d %q", suffix, rr.Code, rr.Body.String())
			require.Equal(t, 404, rr.Code)
		})
	}
}
