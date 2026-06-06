package compress

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZstdInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 2048)
	for i := range samples {
		tm := float64(i) / 2048.0
		physical := 100.0 * math.Sin(2*math.Pi*10.0*tm)
		d := (physical+500)/1000.0*65535 - 32768
		samples[i] = int16(math.Round(d))
	}

	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecZstd, 0)
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressZstd), algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestBestPicksSmallestPayload(t *testing.T) {
	samples := make([]int16, 1024)
	for i := range samples {
		samples[i] = int16(1000 + i%3)
	}
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 0)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressDeltaBitPack, commonCompressLZ4, commonCompressZstd, commonCompressFLAC, commonCompressWavPack}, algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestInt64DODSimple8bRoundTrip(t *testing.T) {
	samples := make([]int64, 500)
	samples[0] = 1000
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int64((i%7)-3)
	}

	payload, algo, err := EncodeInt64SamplesWithCodec(samples, BlockCodecBest)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressDeltaOfDeltaS8b, commonCompressLZ4, commonCompressZstd}, algo)
	assert.Less(t, len(payload), len(samples)*8)

	got, err := DecodeInt64Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEventsDictRoundTrip(t *testing.T) {
	events := []common.Event{
		{Onset: 1000, Duration: 500, ChannelID: 1, Code: "S  1", Description: "spindle"},
		{Onset: 2000, Duration: 0, ChannelID: 1, Code: "S  1", Description: "spindle"},
		{Onset: 3000, Duration: 100, ChannelID: 2, Code: "R  1", Description: "rem"},
	}

	payload, algo, err := EncodeEventsWithCodec(events, BlockCodecZstd)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressRLE, commonCompressLZ4, commonCompressZstd}, algo)

	got, err := DecodeEvents(payload, algo, len(events))
	require.NoError(t, err)
	assert.Equal(t, events, got)
}

func TestFloat32ZstdRoundTrip(t *testing.T) {
	samples := make([]float32, 256)
	for i := range samples {
		samples[i] = float32(10.0 + 0.01*math.Sin(float64(i)/8.0))
	}
	payload, algo, err := EncodeFloat32SamplesWithCodec(samples, BlockCodecZstd)
	require.NoError(t, err)
	assert.Contains(t, []uint8{commonCompressGorilla, commonCompressZstd}, algo)

	got, err := DecodeFloat32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
