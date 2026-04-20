package compress

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
)

// DeltaBitPackCompress compresses int16 samples using delta + bit-packing.
// Format: [FirstValue: 2 bytes][BitWidth: 1 byte][PackedBytes: N bytes]
func DeltaBitPackCompress(samples []int16) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	if len(samples) == 1 {
		return []byte{byte(samples[0]), byte(samples[0] >> 8), 0}, nil
	}

	// Step 1: Delta encoding
	deltas := make([]int32, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		deltas[i-1] = int32(samples[i]) - int32(samples[i-1])
	}

	// Step 2: Determine required bit width (signed)
	maxDelta := int32(0)
	for _, d := range deltas {
		if d < 0 {
			d = -d
		}
		if d > maxDelta {
			maxDelta = d
		}
	}

	// For signed deltas, we need 1 extra bit for sign
	// If all deltas are 0, bitWidth = 0
	var bitWidth uint8
	if maxDelta == 0 {
		bitWidth = 0
	} else {
		// Number of bits to represent maxDelta (unsigned)
		unsignedBits := uint8(bits.Len32(uint32(maxDelta)))
		// Add 1 bit for sign
		bitWidth = unsignedBits + 1
		if bitWidth > 32 {
			bitWidth = 32
		}
	}

	// Step 3: Bit-pack deltas
	// Each delta is stored as signed integer with 'bitWidth' bits
	totalBits := uint64(bitWidth) * uint64(len(deltas))
	packedLen := int((totalBits + 7) / 8)
	packed := make([]byte, packedLen)

	var bitOffset uint64
	for _, d := range deltas {
		// Encode signed delta in bitWidth bits (two's complement)
		var encoded uint32
		if bitWidth == 32 {
			encoded = uint32(d)
		} else {
			// Mask to bitWidth bits
			mask := uint32(1<<bitWidth - 1)
			encoded = uint32(d) & mask
		}

		// Write encoded value starting at bitOffset
		byteOffset := bitOffset / 8
		bitInByte := bitOffset % 8

		// Write up to bitWidth bits across byte boundaries
		remainingBits := uint8(bitWidth)
		valueShift := uint8(0)

		for remainingBits > 0 {
			availBits := 8 - uint8(bitInByte)
			writeBits := remainingBits
			if writeBits > availBits {
				writeBits = availBits
			}

			mask := uint32(1<<writeBits - 1)
			valuePart := (encoded >> valueShift) & mask
			packed[byteOffset] |= byte(valuePart << uint8(bitInByte))

			remainingBits -= writeBits
			valueShift += writeBits
			byteOffset++
			bitInByte = 0
		}

		bitOffset += uint64(bitWidth)
	}

	// Assemble output: FirstValue(2) + BitWidth(1) + PackedData
	result := make([]byte, 3+packedLen)
	binary.LittleEndian.PutUint16(result[0:2], uint16(samples[0]))
	result[2] = bitWidth
	copy(result[3:], packed)

	return result, nil
}

// DeltaBitPackDecompress decompresses data compressed by DeltaBitPackCompress.
func DeltaBitPackDecompress(data []byte, numSamples int) ([]int16, error) {
	if len(data) < 3 {
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}

	firstValue := int16(binary.LittleEndian.Uint16(data[0:2]))
	bitWidth := data[2]

	result := make([]int16, numSamples)
	result[0] = firstValue

	if numSamples == 1 {
		return result, nil
	}

	numDeltas := numSamples - 1
	packedData := data[3:]

	if bitWidth == 0 {
		// All deltas are 0
		for i := 1; i < numSamples; i++ {
			result[i] = result[i-1]
		}
		return result, nil
	}

	// Read deltas
	var bitOffset uint64
	for i := 0; i < numDeltas; i++ {
		byteOffset := bitOffset / 8
		bitInByte := bitOffset % 8

		var encoded uint32
		var bitsRead uint8

		for bitsRead < bitWidth {
			if int(byteOffset) >= len(packedData) {
				return nil, fmt.Errorf("packed data exhausted at delta %d", i)
			}

			availBits := 8 - uint8(bitInByte)
			readBits := bitWidth - bitsRead
			if readBits > availBits {
				readBits = availBits
			}

			mask := uint32(1<<readBits - 1)
			valuePart := uint32(packedData[byteOffset]>>uint8(bitInByte)) & mask
			encoded |= valuePart << bitsRead

			bitsRead += readBits
			byteOffset++
			bitInByte = 0
		}

		// Decode signed value
		var delta int32
		if bitWidth == 32 {
			delta = int32(encoded)
		} else {
			// Sign extend
			signBit := uint32(1) << (bitWidth - 1)
			if encoded&signBit != 0 {
				// Negative: extend sign bits
				delta = int32(encoded | (^uint32(0) << bitWidth))
			} else {
				delta = int32(encoded)
			}
		}

		result[i+1] = result[i] + int16(delta)
		bitOffset += uint64(bitWidth)
	}

	return result, nil
}

// CompressRatio returns compression ratio (uncompressed / compressed)
func CompressRatio(compressed []byte, numSamples int) float64 {
	uncompressed := float64(numSamples * 2) // int16 = 2 bytes
	compressedSize := float64(len(compressed))
	return uncompressed / compressedSize
}

// MaxDelta returns the maximum absolute delta in samples (for diagnostics)
func MaxDelta(samples []int16) int32 {
	if len(samples) < 2 {
		return 0
	}
	max := int32(0)
	for i := 1; i < len(samples); i++ {
		d := int32(samples[i]) - int32(samples[i-1])
		if d < 0 {
			d = -d
		}
		if d > max {
			max = d
		}
	}
	return max
}

// BestBitWidth calculates optimal bit width for given deltas
func BestBitWidth(samples []int16) uint8 {
	max := MaxDelta(samples)
	if max == 0 {
		return 0
	}
	unsignedBits := uint8(bits.Len32(uint32(max)))
	bw := unsignedBits + 1 // +1 for sign
	if bw > 32 {
		bw = 32
	}
	return bw
}

// WorstCaseSize returns the maximum compressed size for given samples
func WorstCaseSize(numSamples int) int {
	// FirstValue(2) + BitWidth(1) + packed data
	// Worst case: 32 bits per delta
	return 3 + (numSamples-1)*4
}

// IsWorthCompressing checks if compression would save space
func IsWorthCompressing(samples []int16) bool {
	if len(samples) < 2 {
		return false
	}
	bw := BestBitWidth(samples)
	if bw >= 16 {
		return false // No savings possible
	}
	// Estimate compressed size
	totalBits := uint64(bw) * uint64(len(samples)-1)
	packedLen := int((totalBits + 7) / 8)
	estimatedSize := 3 + packedLen
	return estimatedSize < len(samples)*2
}
