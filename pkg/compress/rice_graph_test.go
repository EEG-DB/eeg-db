package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraphRiceInt16RoundTripAndParentSelection(t *testing.T) {
	const (
		n  = 1536
		ch = 5
	)
	channels := make([][]int16, ch)
	ids := make([]uint16, ch)
	for c := 0; c < ch; c++ {
		ids[c] = uint16(c)
		channels[c] = make([]int16, n)
	}
	for i := 0; i < n; i++ {
		base := int16(1000 + i/3 + (i%17 - 8))
		channels[0][i] = base
		for c := 1; c < ch; c++ {
			channels[c][i] = channels[c-1][i] + int16((i+c)%3-1)
		}
	}

	graph, err := EncodeGraphRiceInt16(channels, ids, 512)
	require.NoError(t, err)
	ref, err := EncodeMCRiceInt16(channels, ids, 512)
	require.NoError(t, err)
	assert.Less(t, len(graph), len(ref))

	hdr, err := ParseGraphRice(graph)
	require.NoError(t, err)
	assert.Equal(t, int16(-1), hdr.Parents[0])
	assert.Contains(t, hdr.Parents[1:], int16(1))

	for c := 0; c < ch; c++ {
		got, err := DecodeGraphRiceInt16Channel(graph, c, 0, n)
		require.NoError(t, err)
		assert.Equal(t, channels[c], got)

		part, err := DecodeGraphRiceInt16Channel(graph, c, 400, 777)
		require.NoError(t, err)
		assert.Equal(t, channels[c][400:777], part)
	}
}

func TestGraphRiceInt24RoundTrip(t *testing.T) {
	const n = 768
	ch0 := make([]int32, n)
	ch1 := make([]int32, n)
	ch2 := make([]int32, n)
	for i := 0; i < n; i++ {
		ch0[i] = int32(500_000 + i*7 + i%13)
		ch1[i] = ch0[i] + int32((i%5)-2)
		ch2[i] = ch1[i] + int32((i%3)-1)
	}

	blob, err := EncodeGraphRiceInt24([][]int32{ch0, ch1, ch2}, []uint16{10, 11, 12}, 256)
	require.NoError(t, err)

	got0, err := DecodeGraphRiceInt24Channel(blob, 0, 0, n)
	require.NoError(t, err)
	got1, err := DecodeGraphRiceInt24Channel(blob, 1, 100, 240)
	require.NoError(t, err)
	got2, err := DecodeGraphRiceInt24Channel(blob, 2, 0, n)
	require.NoError(t, err)
	assert.Equal(t, ch0, got0)
	assert.Equal(t, ch1[100:240], got1)
	assert.Equal(t, ch2, got2)
}
