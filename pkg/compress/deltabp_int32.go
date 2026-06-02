package compress

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

// DeltaBitPackCompressInt32 compresses int32 samples using delta + bit-packing.
// Format: [FirstValue: 4 bytes][BitWidth: 1 byte][PackedBytes: N bytes]
func DeltaBitPackCompressInt32(samples []int32) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	if len(samples) == 1 {
		return []byte{
			byte(samples[0]), byte(samples[0] >> 8), byte(samples[0] >> 16), byte(samples[0] >> 24),
			0,
		}, nil
	}

	deltas := make([]int64, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		deltas[i-1] = int64(samples[i]) - int64(samples[i-1])
	}

	maxDelta := int64(0)
	for _, d := range deltas {
		if d < 0 {
			d = -d
		}
		if d > maxDelta {
			maxDelta = d
		}
	}

	var bitWidth uint8
	if maxDelta == 0 {
		bitWidth = 0
	} else {
		unsignedBits := uint8(bits.Len64(uint64(maxDelta)))
		bitWidth = unsignedBits + 1
		if bitWidth > 64 {
			bitWidth = 64
		}
	}

	totalBits := uint64(bitWidth) * uint64(len(deltas))
	packedLen := int((totalBits + 7) / 8)
	packed := make([]byte, packedLen)

	var bitOffset uint64
	for _, d := range deltas {
		var encoded uint64
		if bitWidth == 64 {
			encoded = uint64(d)
		} else {
			mask := uint64(1<<bitWidth - 1)
			encoded = uint64(d) & mask
		}

		byteOffset := bitOffset / 8
		bitInByte := bitOffset % 8
		remainingBits := bitWidth
		valueShift := uint8(0)

		for remainingBits > 0 {
			availBits := 8 - uint8(bitInByte)
			writeBits := remainingBits
			if writeBits > availBits {
				writeBits = availBits
			}
			mask := uint64(1<<writeBits - 1)
			valuePart := (encoded >> valueShift) & mask
			packed[byteOffset] |= byte(valuePart << uint8(bitInByte))
			remainingBits -= writeBits
			valueShift += writeBits
			byteOffset++
			bitInByte = 0
		}
		bitOffset += uint64(bitWidth)
	}

	result := make([]byte, 5+packedLen)
	binary.LittleEndian.PutUint32(result[0:4], uint32(samples[0]))
	result[4] = bitWidth
	copy(result[5:], packed)
	return result, nil
}

// DeltaBitPackDecompressInt32 decompresses data from DeltaBitPackCompressInt32.
func DeltaBitPackDecompressInt32(data []byte, numSamples int) ([]int32, error) {
	if len(data) < 5 {
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}

	firstValue := int32(binary.LittleEndian.Uint32(data[0:4]))
	bitWidth := data[4]

	result := make([]int32, numSamples)
	result[0] = firstValue
	if numSamples == 1 {
		return result, nil
	}

	numDeltas := numSamples - 1
	packedData := data[5:]

	if bitWidth == 0 {
		for i := 1; i < numSamples; i++ {
			result[i] = result[i-1]
		}
		return result, nil
	}

	var bitOffset uint64
	for i := 0; i < numDeltas; i++ {
		byteOffset := bitOffset / 8
		bitInByte := bitOffset % 8

		var encoded uint64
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
			mask := uint64(1<<readBits - 1)
			valuePart := uint64(packedData[byteOffset]>>uint8(bitInByte)) & mask
			encoded |= valuePart << bitsRead
			bitsRead += readBits
			byteOffset++
			bitInByte = 0
		}

		var delta int64
		if bitWidth == 64 {
			delta = int64(encoded)
		} else {
			signBit := uint64(1) << (bitWidth - 1)
			if encoded&signBit != 0 {
				delta = int64(encoded | (^uint64(0) << bitWidth))
			} else {
				delta = int64(encoded)
			}
		}

		result[i+1] = result[i] + int32(delta)
		bitOffset += uint64(bitWidth)
	}

	return result, nil
}

// MaxDeltaInt32 returns the maximum absolute delta in int32 samples.
func MaxDeltaInt32(samples []int32) int64 {
	if len(samples) < 2 {
		return 0
	}
	max := int64(0)
	for i := 1; i < len(samples); i++ {
		d := int64(samples[i]) - int64(samples[i-1])
		if d < 0 {
			d = -d
		}
		if d > max {
			max = d
		}
	}
	return max
}

// BestBitWidthInt32 calculates optimal bit width for int32 deltas.
func BestBitWidthInt32(samples []int32) uint8 {
	max := MaxDeltaInt32(samples)
	if max == 0 {
		return 0
	}
	unsignedBits := uint8(bits.Len64(uint64(max)))
	bw := unsignedBits + 1
	if bw > 64 {
		bw = 64
	}
	return bw
}

// IsWorthCompressingInt32 checks if int32 delta-bitpack would save space vs raw storage.
// rawBytesPerSample is the uncompressed wire size per sample (3 for int24, 4 for int32).
func IsWorthCompressingInt32(samples []int32, rawBytesPerSample int) bool {
	if len(samples) < 2 || rawBytesPerSample <= 0 {
		return false
	}
	bw := BestBitWidthInt32(samples)
	if bw >= 32 {
		return false
	}
	totalBits := uint64(bw) * uint64(len(samples)-1)
	packedLen := int((totalBits + 7) / 8)
	estimatedSize := 5 + packedLen
	return estimatedSize < len(samples)*rawBytesPerSample
}
