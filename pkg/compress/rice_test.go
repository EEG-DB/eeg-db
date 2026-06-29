package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPredictiveRiceInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 1024)
	for i := range samples {
		// Smooth second-order trend with small periodic EEG-like residuals.
		samples[i] = int16(1000 + i/4 + (i%7 - 3))
	}

	payload, err := EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodePredictiveRiceInt16Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	part, err := DecodePredictiveRiceInt16Range(payload, len(samples), 100, 180)
	require.NoError(t, err)
	assert.Equal(t, samples[100:180], part)
}

func TestPredictiveRiceInt32RoundTrip(t *testing.T) {
	samples := make([]int32, 1024)
	for i := range samples {
		samples[i] = int32(1_000_000 + i*3 + (i%11 - 5))
	}

	payload, err := EncodePredictiveRiceInt32(samples)
	require.NoError(t, err)
	assert.Less(t, len(payload), len(samples)*3)

	got, err := DecodePredictiveRiceInt32Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	part, err := DecodePredictiveRiceInt32Range(payload, len(samples), 200, 260)
	require.NoError(t, err)
	assert.Equal(t, samples[200:260], part)
}

func TestPredictiveRicePartitionedBeatsSingleK(t *testing.T) {
	samples := make([]int32, 1024)
	x := int32(1000)
	for i := range samples {
		if i < len(samples)/2 {
			x += 1 + int32(i%3-1)
		} else {
			x += int32((i*37)%257) - 128
		}
		samples[i] = x
	}

	residuals := predictiveRiceResiduals(samples)
	v1 := encodePredictiveRiceV1(samples[0], residuals, 31)
	payload, err := EncodePredictiveRiceInt32(samples)
	require.NoError(t, err)
	assert.Equal(t, byte(2), payload[4], "partitioned Rice should be selected")
	assert.Less(t, len(payload), len(v1))

	got, err := DecodePredictiveRiceInt32Range(payload, len(samples), 123, 789)
	require.NoError(t, err)
	assert.Equal(t, samples[123:789], got)
}

func TestBestIncludesPredictiveRiceCandidate(t *testing.T) {
	samples := make([]int16, 4096)
	for i := range samples {
		samples[i] = int16(200 + i/8)
	}

	ricePayload, err := EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	deltaPayload, err := encodeSegmentedInt16(samples, SegmentSamplesForRate(512))
	require.NoError(t, err)
	assert.Less(t, len(ricePayload), len(deltaPayload))

	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 512)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressPredictiveRice, commonCompressLZ4, commonCompressZstd, commonCompressFLAC, commonCompressWavPack}, algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
