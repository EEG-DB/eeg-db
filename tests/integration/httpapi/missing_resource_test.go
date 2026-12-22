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
		{"OldReference", "/channels/data?ids=0&reference=3", 400},
		{"OldSingleRef", "/channels/0/data?ref=0", 400},
		{"OldMarks", "/channels/0/data?include_quality_marks=1", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.Request(t, "GET", path+tc.suffix, nil)
			require.Equal(t, tc.want, rr.Code, rr.Body.String())
		})
	}
	for _, suffix := range []string{"/erp", "/epochs", "/trials", "/psd"} {
		require.Equal(t, 404, h.Request(t, "GET", path+suffix, nil).Code, suffix)
	}
	// The quality/{annotationID} mutation route matches these paths but rejects the methods.
	for _, suffix := range []string{"/quality/score", "/quality/scores"} {
		require.Equal(t, 405, h.Request(t, "GET", path+suffix, nil).Code)
	}
	require.Equal(t, 405, h.Request(t, "POST", path+"/quality/scan", nil).Code)
	require.Equal(t, 400, h.Request(t, "POST", "/api/v1/admin/jobs", map[string]any{"type": "quality_scan", "study_id": study.StudyID}).Code)
}
