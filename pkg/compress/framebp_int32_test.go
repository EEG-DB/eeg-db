package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFrameBitPackInt32RoundTrip(t *testing.T) {
	samples := []int32{100000, 100003, 100001, 100015, 100000, 100007}

	enc, err := FrameBitPackCompressInt32(samples)
	require.NoError(t, err)

	got, err := FrameBitPackDecompressInt32(enc, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFrameBitPackInt32Range(t *testing.T) {
	samples := make([]int32, 1000)
	for i := range samples {
		samples[i] = 500000 + int32((i*7)%31)
	}

	enc, err := FrameBitPackCompressInt32(samples)
	require.NoError(t, err)

	got, err := FrameBitPackDecompressInt32Range(enc, len(samples), 250, 350)
	require.NoError(t, err)
	assert.Equal(t, samples[250:350], got)
}
