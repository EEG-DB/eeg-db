package httpapi

import (
	"encoding/json"
	"testing"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyResponseExcludesStorageInternals(t *testing.T) {
	study := &domain.Study{
		StudyID: "study-1",
		Name:    "baseline",
		Events:  []domain.Event{{Code: "secret-event"}},
		SourceFile: &domain.SourceFileMetadata{
			OriginalName: "recording.edf",
			SourceURI:    "file:///recording.edf",
		},
	}

	data, err := json.Marshal(newStudyResponse(study.Metadata()))
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	assert.Equal(t, "study-1", payload["study_id"])
	assert.NotContains(t, payload, "events")
	source, ok := payload["source_file"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "file:///recording.edf", source["source_uri"])
}
