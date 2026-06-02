package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeltaBitPackInt32Roundtrip(t *testing.T) {
	samples := []int32{100000, 100010, 100020, 100015, 100030}
	compressed, err := DeltaBitPackCompressInt32(samples)
	require.NoError(t, err)
	got, err := DeltaBitPackDecompressInt32(compressed, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
