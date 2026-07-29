package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyResponseExcludesStorageInternals(t *testing.T) {
	study := &domain.Study{
		StudyID: "study-1",
		Name:    "baseline",
		Events:  []domain.Event{{Code: "secret-event"}},
		SSTableFiles: []domain.SSTableRef{{
			FilePath: "/srv/eegdb/databases/lab/sstables/private.edb",
		}},
		SourceFile: &domain.SourceFileMetadata{
			OriginalName: "recording.edf",
			StoredPath:   "/srv/eegdb/databases/lab/tmp/upload.edf",
			SourceURI:    "/srv/eegdb/databases/lab/tmp/upload.edf",
		},
	}

	data, err := json.Marshal(newStudyResponse(study.Metadata()))
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	assert.Equal(t, "study-1", payload["study_id"])
	assert.NotContains(t, payload, "events")
	assert.NotContains(t, payload, "sstable_files")
	source, ok := payload["source_file"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, source, "stored_path")
	assert.NotContains(t, source, "source_uri")
}
