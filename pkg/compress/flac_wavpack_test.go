package compress

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func synthInt16(n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		tm := float64(i) / float64(n)
		physical := 100.0 * math.Sin(2*math.Pi*10.0*tm)
		d := (physical+500)/1000.0*65535 - 32768
		out[i] = int16(math.Round(d))
	}
	return out
}

func TestFLACInt16RoundTrip(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecFLAC, 250)
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressFLAC), algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestWavPackInt16RoundTrip(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecWavPack, 250)
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressWavPack), algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFLACPartialRangeMatchesFull(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecFLAC, 250)
	require.NoError(t, err)

	full, err := DecodeInt16SamplesRange(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	partial, err := DecodeInt16SamplesRange(payload, algo, len(samples), 600, 1200)
	require.NoError(t, err)
	assert.Equal(t, full[600:1200], partial)
}

func TestWavPackPartialRangeMatchesFull(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecWavPack, 250)
	require.NoError(t, err)

	full, err := DecodeInt16SamplesRange(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	partial, err := DecodeInt16SamplesRange(payload, algo, len(samples), 800, 1600)
	require.NoError(t, err)
	assert.Equal(t, full[800:1600], partial)
}

func TestBestMaySelectFLACOrWavPack(t *testing.T) {
	samples := synthInt16(1024)
	for i := range samples {
		samples[i] = int16(1000 + i%3)
	}
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 256)
	require.NoError(t, err)
	assert.Contains(t, []uint8{
		commonCompressDeltaBitPack,
		commonCompressLZ4,
		commonCompressZstd,
		commonCompressFLAC,
		commonCompressWavPack,
	}, algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFLACInt24RoundTrip(t *testing.T) {
	samples := make([]int32, 512)
	for i := range samples {
		samples[i] = int32(10000 + (i%5)*100)
	}
	payload, algo, err := EncodeInt32SamplesWithCodec(samples, BlockCodecFLAC, 256)
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressFLAC), algo)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestWavPackInt24RoundTrip(t *testing.T) {
	samples := make([]int32, 512)
	for i := range samples {
		samples[i] = int32(10000 + (i%5)*100)
	}
	payload, algo, err := EncodeInt32SamplesWithCodec(samples, BlockCodecWavPack, 256)
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressWavPack), algo)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
