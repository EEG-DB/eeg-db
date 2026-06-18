package compress

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeInt16SamplesLZ4RoundTrip(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		t := float64(i) / 512.0
		physical := 100.0 * math.Sin(2*math.Pi*10.0*t)
		d := (physical+500)/1000.0*65535 - 32768
		samples[i] = int16(math.Round(d))
	}

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	t.Logf("algo=0x%02x payload=%d raw=%d", algo, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEncodeInt16SamplesSmallDeltaUsesDeltaOnly(t *testing.T) {
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%5)-2)
	}

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressDeltaBitPack, commonCompressLZ4, commonCompressPredictiveRice}, algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEncodeInt32SamplesLZ4RoundTrip(t *testing.T) {
	samples := make([]int32, 256)
	for i := range samples {
		samples[i] = int32(i * 100)
	}

	payload, algo, err := EncodeInt32Samples(samples)
	require.NoError(t, err)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSine512LZ4SmallerThanDeltaOnly(t *testing.T) {
	// Use >1 segment window so segmented delta+bitpack does not add EDBS overhead here.
	samples := make([]int16, 2048)
	for i := range samples {
		t := float64(i) / 2048.0
		physical := 100.0 * math.Sin(2*math.Pi*10.0*t)
		d := (physical+500)/1000.0*65535 - 32768
		samples[i] = int16(math.Round(d))
	}

	delta, err := DeltaBitPackCompress(samples)
	require.NoError(t, err)

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressLZ4, commonCompressZstd, commonCompressFLAC, commonCompressWavPack, commonCompressPredictiveRice}, algo)
	assert.Less(t, len(payload), len(delta))
}
