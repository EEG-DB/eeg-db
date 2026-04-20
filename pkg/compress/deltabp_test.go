package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeltaBitPackRoundTrip(t *testing.T) {
	tests := []struct {
		name   string
		input  []int16
	}{
		{"all_zeros", []int16{0, 0, 0, 0, 0, 0, 0, 0}},
		{"constant", []int16{100, 100, 100, 100, 100}},
		{"small_delta", []int16{100, 102, 101, 103, 105, 104, 106}},
		{"alternating", []int16{0, 1, 0, 1, 0, 1}},
		{"ramp", []int16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}},
		{"negative", []int16{-100, -102, -101, -103, -105}},
		{"mixed", []int16{-5, -2, 0, 3, 7, 4, 1}},
		{"large_delta", []int16{0, 1000, -1000, 500, -500}},
		{"max_values", []int16{32767, 32766, 32767, 32765}},
		{"min_values", []int16{-32768, -32767, -32768, -32766}},
		{"single", []int16{42}},
		{"two_values", []int16{100, 105}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compressed, err := DeltaBitPackCompress(tt.input)
			require.NoError(t, err)

			output, err := DeltaBitPackDecompress(compressed, len(tt.input))
			require.NoError(t, err)

			assert.Equal(t, tt.input, output)
		})
	}
}

func TestDeltaBitPackCompressionRatio(t *testing.T) {
	// Simulate EEG-like data: small deltas
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		delta := int16((i % 5) - 2) // Small deltas between -2 and +2
		samples[i] = samples[i-1] + delta
	}

	compressed, err := DeltaBitPackCompress(samples)
	require.NoError(t, err)

	ratio := CompressRatio(compressed, len(samples))
	t.Logf("Compression ratio: %.2fx", ratio)

	// Should compress well (at least 3x for small deltas)
	assert.Greater(t, ratio, 3.0)
}

func TestDeltaBitPackWorstCase(t *testing.T) {
	// Large random deltas: compression may not help
	samples := make([]int16, 100)
	for i := range samples {
		samples[i] = int16(i * 1000) // Large deltas
	}

	compressed, err := DeltaBitPackCompress(samples)
	require.NoError(t, err)

	// Verify round-trip still works
	output, err := DeltaBitPackDecompress(compressed, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, output)
}

func TestDeltaBitPackEmpty(t *testing.T) {
	_, err := DeltaBitPackCompress([]int16{})
	assert.Error(t, err)
}

func BenchmarkDeltaBitPackCompress(b *testing.B) {
	samples := make([]int16, 10000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%7)-3)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DeltaBitPackCompress(samples)
	}
}

func BenchmarkDeltaBitPackDecompress(b *testing.B) {
	samples := make([]int16, 10000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%7)-3)
	}
	compressed, _ := DeltaBitPackCompress(samples)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DeltaBitPackDecompress(compressed, len(samples))
	}
}
