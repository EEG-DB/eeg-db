package application

import (
	"testing"
	"time"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEpochAnalysisHelpers(t *testing.T) {
	study := &domain.Study{
		RecordStartTime: time.Unix(10, 0),
		Channels: []domain.ChannelDef{
			{ChannelID: 1, SampleRate: 100},
			{ChannelID: 2, SampleRate: 100},
		},
	}
	rate, err := CommonSampleRate(study, []uint16{1, 2})
	require.NoError(t, err)
	assert.Equal(t, float64(100), rate)

	start, end := EpochIndexRange(study, 10_000_000, 11_000_000, rate)
	assert.Equal(t, uint64(0), start)
	assert.Equal(t, uint64(100), end)
}

func TestERPBaselineAndArtifactOverlap(t *testing.T) {
	values := []float64{1, 3, 10, 12}
	start, end := int64(-2), int64(0)
	ApplyBaseline(values, &start, &end, 2, 1000)
	assert.Equal(t, []float64{-1, 1, 8, 10}, values)

	artifacts := []domain.Event{{Type: domain.EventTypeArtifact, Onset: 100, Duration: 20, Code: "blink"}}
	assert.Len(t, OverlappingArtifacts(artifacts, 110, 130), 1)
	assert.Empty(t, OverlappingArtifacts(artifacts, 120, 130))
}
