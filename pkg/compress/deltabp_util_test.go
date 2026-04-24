package compress

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMaxDeltaEmpty(t *testing.T) {
	assert.Equal(t, int32(0), MaxDelta(nil))
	assert.Equal(t, int32(0), MaxDelta([]int16{}))
}

func TestMaxDeltaSingleElement(t *testing.T) {
	assert.Equal(t, int32(0), MaxDelta([]int16{100}))
}

func TestMaxDeltaAllSame(t *testing.T) {
	samples := []int16{100, 100, 100, 100}
	assert.Equal(t, int32(0), MaxDelta(samples))
}

func TestMaxDeltaIncreasing(t *testing.T) {
	samples := []int16{0, 10, 30, 60, 100}
	// deltas: 10, 20, 30, 40
	assert.Equal(t, int32(40), MaxDelta(samples))
}

func TestMaxDeltaNegative(t *testing.T) {
	samples := []int16{100, 90, 70, 40, 0}
	// deltas: -10, -20, -30, -40 -> abs: 10, 20, 30, 40
	assert.Equal(t, int32(40), MaxDelta(samples))
}

func TestMaxDeltaMixed(t *testing.T) {
	samples := []int16{0, 50, -50, 100, -100}
	// deltas: 50, -100, 150, -200 -> abs: 50, 100, 150, 200
	assert.Equal(t, int32(200), MaxDelta(samples))
}

func TestBestBitWidthEmpty(t *testing.T) {
	assert.Equal(t, uint8(0), BestBitWidth(nil))
	assert.Equal(t, uint8(0), BestBitWidth([]int16{}))
}

func TestBestBitWidthSingleElement(t *testing.T) {
	assert.Equal(t, uint8(0), BestBitWidth([]int16{100}))
}

func TestBestBitWidthAllSame(t *testing.T) {
	samples := []int16{50, 50, 50, 50}
	assert.Equal(t, uint8(0), BestBitWidth(samples))
}

func TestBestBitWidthSmallDeltas(t *testing.T) {
	samples := []int16{0, 1, 2, 3, 4}
	// max delta = 1, unsigned bits = 1, bitWidth = 2
	assert.Equal(t, uint8(2), BestBitWidth(samples))
}

func TestBestBitWidthLargeDeltas(t *testing.T) {
	samples := []int16{0, 1000, -1000, 2000, -2000}
	// max delta = 4000, unsigned bits = 12, bitWidth = 13
	assert.Equal(t, uint8(13), BestBitWidth(samples))
}

func TestBestBitWidthCappedAt32(t *testing.T) {
	// Max possible delta for int16: 32767 - (-32768) = 65535
	// unsigned bits = 16, bitWidth = 17 (not capped)
	// Verify the cap logic doesn't break normal cases
	samples := []int16{-32768, 32767, -32768, 32767}
	bw := BestBitWidth(samples)
	assert.LessOrEqual(t, bw, uint8(32))
}

func TestWorstCaseSize(t *testing.T) {
	// WorstCaseSize = 3 + (numSamples - 1) * 4
	assert.Equal(t, 3, WorstCaseSize(1))
	assert.Equal(t, 7, WorstCaseSize(2))
	assert.Equal(t, 11, WorstCaseSize(3))
	assert.Equal(t, 103, WorstCaseSize(26))
}

func TestWorstCaseSizeLarge(t *testing.T) {
	expected := 3 + 999*4
	assert.Equal(t, expected, WorstCaseSize(1000))
}

func TestIsWorthCompressingEmpty(t *testing.T) {
	assert.False(t, IsWorthCompressing(nil))
	assert.False(t, IsWorthCompressing([]int16{}))
}

func TestIsWorthCompressingSingleElement(t *testing.T) {
	assert.False(t, IsWorthCompressing([]int16{100}))
}

func TestIsWorthCompressingConstantValues(t *testing.T) {
	samples := []int16{100, 100, 100, 100, 100}
	// bitWidth = 0, estimated size = 3 + 0 = 3
	// uncompressed = 5 * 2 = 10
	// 3 < 10, so worth it
	assert.True(t, IsWorthCompressing(samples))
}

func TestIsWorthCompressingSmallDeltas(t *testing.T) {
	samples := []int16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	// max delta = 1, bitWidth = 2
	// totalBits = 2 * 9 = 18, packedLen = 3
	// estimatedSize = 3 + 3 = 6
	// uncompressed = 10 * 2 = 20
	// 6 < 20, so worth it
	assert.True(t, IsWorthCompressing(samples))
}

func TestIsWorthCompressingLargeDeltas(t *testing.T) {
	// With bitWidth >= 16, not worth it
	// Create alternating min/max values
	samples := []int16{-32768, 32767, -32768, 32767, -32768, 32767}
	// max delta = 65535, unsigned bits = 16, bitWidth = 17
	// 17 >= 16, so returns false
	assert.False(t, IsWorthCompressing(samples))
}

func TestCompressRatioBasic(t *testing.T) {
	// uncompressed: 10 samples * 2 bytes = 20 bytes
	// compressed: 5 bytes
	ratio := CompressRatio([]byte{1, 2, 3, 4, 5}, 10)
	assert.Equal(t, 20.0/5.0, ratio)
}

func TestCompressRatioNoCompression(t *testing.T) {
	// 10 samples, 20 bytes uncompressed
	// 20 bytes compressed -> ratio = 1.0
	ratio := CompressRatio(make([]byte, 20), 10)
	assert.Equal(t, 1.0, ratio)
}

func TestCompressRatioHighCompression(t *testing.T) {
	// 1000 samples, 2000 bytes uncompressed
	// 50 bytes compressed -> ratio = 40.0
	ratio := CompressRatio(make([]byte, 50), 1000)
	assert.Equal(t, 40.0, ratio)
}

func TestDeltaBitPackCompressDecompressRoundTrip(t *testing.T) {
	// Test with various patterns
	testCases := [][]int16{
		{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		{100, 100, 100, 100, 100},
		{-100, -50, 0, 50, 100},
		{0, 0, 0, 0, 0},
		{-32768, 32767, -32768, 32767},
	}

	for _, samples := range testCases {
		compressed, err := DeltaBitPackCompress(samples)
		assert.NoError(t, err)

		decompressed, err := DeltaBitPackDecompress(compressed, len(samples))
		assert.NoError(t, err)
		assert.Equal(t, samples, decompressed)
	}
}
