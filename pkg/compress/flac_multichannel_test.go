package compress

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCFBInt16RoundTrip(t *testing.T) {
	const n = 512
	ch0 := make([]int16, n)
	ch1 := make([]int16, n)
	for i := 0; i < n; i++ {
		tm := float64(i) / float64(n)
		ch0[i] = int16(1000 + int(math.Round(50*math.Sin(2*math.Pi*10*tm))))
		ch1[i] = int16(1000 + int(math.Round(50*math.Cos(2*math.Pi*10*tm))))
	}
	blob, err := EncodeMCFBInt16([][]int16{ch0, ch1}, []uint16{0, 1}, 256)
	require.NoError(t, err)

	got0, err := DecodeMCFBInt16Channel(blob, 0, 0, n)
	require.NoError(t, err)
	got1, err := DecodeMCFBInt16Channel(blob, 1, 0, n)
	require.NoError(t, err)
	assert.Equal(t, ch0, got0)
	assert.Equal(t, ch1, got1)
}

func TestMCFBPartialRangeMatchesFull(t *testing.T) {
	const n = 2500
	ch0 := synthInt16(n)
	ch1 := make([]int16, n)
	for i := range ch1 {
		ch1[i] = int16(i % 17)
	}
	blob, err := EncodeMCFBInt16([][]int16{ch0, ch1}, []uint16{0, 1}, 250)
	require.NoError(t, err)

	for _, ch := range []int{0, 1} {
		full, err := DecodeMCFBInt16Channel(blob, ch, 0, n)
		require.NoError(t, err)
		part, err := DecodeMCFBInt16Channel(blob, ch, 700, 1400)
		require.NoError(t, err)
		assert.Equal(t, full[700:1400], part)
	}
}

func TestMCFBInt24RoundTrip(t *testing.T) {
	const n = 400
	ch0 := make([]int32, n)
	ch1 := make([]int32, n)
	for i := 0; i < n; i++ {
		ch0[i] = int32(10000 + i%7)
		ch1[i] = int32(10000 - i%5)
	}
	blob, err := EncodeMCFBInt24([][]int32{ch0, ch1}, []uint16{2, 3}, 250)
	require.NoError(t, err)

	got0, err := DecodeMCFBInt24Channel(blob, 0, 0, n)
	require.NoError(t, err)
	got1, err := DecodeMCFBInt24Channel(blob, 1, 0, n)
	require.NoError(t, err)
	assert.Equal(t, ch0, got0)
	assert.Equal(t, ch1, got1)
}
