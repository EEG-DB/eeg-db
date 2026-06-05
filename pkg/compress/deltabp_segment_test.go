package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSegmentedInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%5)-2)
	}
	enc, err := encodeSegmentedInt16(samples, 250)
	require.NoError(t, err)
	assert.True(t, isSegmentedDeltaPayload(enc))

	got, err := decodeSegmentedInt16(enc, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSegmentedInt32RoundTrip(t *testing.T) {
	samples := make([]int32, 1000)
	for i := range samples {
		samples[i] = int32(i * 3)
	}
	enc, err := encodeSegmentedInt32(samples, 250)
	require.NoError(t, err)
	assert.True(t, isSegmentedDeltaPayload(enc))

	got, err := decodeSegmentedInt32(enc, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestLegacyNonSegmentedStillDecodes(t *testing.T) {
	samples := []int16{10, 11, 12, 13}
	legacy, err := DeltaBitPackCompress(samples)
	require.NoError(t, err)
	got, err := decodeSegmentedInt16(legacy, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
