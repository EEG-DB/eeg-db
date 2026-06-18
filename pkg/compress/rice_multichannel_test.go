package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCRiceInt16RoundTripManyChannels(t *testing.T) {
	const (
		n  = 1024
		ch = 12
	)
	channels := make([][]int16, ch)
	ids := make([]uint16, ch)
	for c := 0; c < ch; c++ {
		ids[c] = uint16(c)
		channels[c] = make([]int16, n)
		for i := range channels[c] {
			base := int16(1000 + i/4 + (i%9 - 4))
			channels[c][i] = base + int16(c*3+(i+c)%5)
		}
	}

	blob, err := EncodeMCRiceInt16(channels, ids, 512)
	require.NoError(t, err)
	assert.Less(t, len(blob), ch*n*2)

	for c := 0; c < ch; c++ {
		got, err := DecodeMCRiceInt16Channel(blob, c, 0, n)
		require.NoError(t, err)
		assert.Equal(t, channels[c], got)

		part, err := DecodeMCRiceInt16Channel(blob, c, 200, 350)
		require.NoError(t, err)
		assert.Equal(t, channels[c][200:350], part)
	}
}

func TestMCRiceInt24RoundTrip(t *testing.T) {
	const n = 512
	ch0 := make([]int32, n)
	ch1 := make([]int32, n)
	for i := 0; i < n; i++ {
		ch0[i] = int32(1_000_000 + i*2 + i%7)
		ch1[i] = ch0[i] + int32(20+i%3)
	}

	blob, err := EncodeMCRiceInt24([][]int32{ch0, ch1}, []uint16{0, 1}, 256)
	require.NoError(t, err)

	got0, err := DecodeMCRiceInt24Channel(blob, 0, 0, n)
	require.NoError(t, err)
	got1, err := DecodeMCRiceInt24Channel(blob, 1, 0, n)
	require.NoError(t, err)
	assert.Equal(t, ch0, got0)
	assert.Equal(t, ch1, got1)
}
