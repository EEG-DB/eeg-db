package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyMetadataExcludesStorageState(t *testing.T) {
	study := &Study{
		StudyID:      "study-1",
		Channels:     []ChannelDef{{ChannelID: 1}},
		SSTableFiles: []SSTableRef{{FilePath: "/private/data.edb"}},
		Events:       []Event{{Code: "internal"}},
		SourceFile: &SourceFileMetadata{
			StoredPath: "/private/upload.edf",
			SourceURI:  "/private/upload.edf",
		},
	}

	metadata := study.Metadata()

	assert.Equal(t, "study-1", metadata.StudyID)
	assert.Empty(t, metadata.SourceFile.SourceURI)
	assert.NotSame(t, &study.Channels[0], &metadata.Channels[0])
}
