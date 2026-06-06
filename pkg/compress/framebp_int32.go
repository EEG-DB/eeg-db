package compress

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

// FrameBitPackCompressInt32 stores int32 samples as min(sample)+bitpacked offsets.
// Format: [BaseValue:int32][BitWidth:uint8][PackedOffsets:N bytes].
func FrameBitPackCompressInt32(samples []int32) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	minVal, maxVal := samples[0], samples[0]
	for _, v := range samples[1:] {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}
	width := uint8(0)
	valueRange := uint64(int64(maxVal) - int64(minVal))
	if valueRange > 0 {
		width = uint8(bits.Len64(valueRange))
	}

	packedLen := int((uint64(width)*uint64(len(samples)) + 7) / 8)
	out := make([]byte, 5+packedLen)
	binary.LittleEndian.PutUint32(out[0:4], uint32(minVal))
	out[4] = width
	if width == 0 {
		return out, nil
	}

	packed := out[5:]
	var bitOffset uint64
	for _, v := range samples {
		writeBits(packed, bitOffset, width, uint64(int64(v)-int64(minVal)))
		bitOffset += uint64(width)
	}
	return out, nil
}

func FrameBitPackDecompressInt32(data []byte, numSamples int) ([]int32, error) {
	return FrameBitPackDecompressInt32Range(data, numSamples, 0, numSamples)
}

func FrameBitPackDecompressInt32Range(data []byte, numSamples, start, end int) ([]int32, error) {
	if len(data) < 5 {
		return nil, fmt.Errorf("frame bitpack data too short: %d bytes", len(data))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if start == end {
		return nil, nil
	}

	base := int32(binary.LittleEndian.Uint32(data[0:4]))
	width := data[4]
	if width > 32 {
		return nil, fmt.Errorf("invalid frame bit width: %d", width)
	}
	wantPacked := int((uint64(width)*uint64(numSamples) + 7) / 8)
	packed := data[5:]
	if len(packed) < wantPacked {
		return nil, fmt.Errorf("frame bitpack payload truncated: got %d want %d", len(packed), wantPacked)
	}

	out := make([]int32, end-start)
	if width == 0 {
		for i := range out {
			out[i] = base
		}
		return out, nil
	}

	bitOffset := uint64(width) * uint64(start)
	for i := range out {
		offset := readBits(packed, bitOffset, width)
		out[i] = int32(int64(base) + int64(offset))
		bitOffset += uint64(width)
	}
	return out, nil
}

func writeBits(dst []byte, bitOffset uint64, width uint8, value uint64) {
	byteOffset := bitOffset / 8
	bitInByte := bitOffset % 8
	remaining := width
	shift := uint8(0)
	for remaining > 0 {
		avail := 8 - uint8(bitInByte)
		n := remaining
		if n > avail {
			n = avail
		}
		mask := uint64(1<<n - 1)
		dst[byteOffset] |= byte(((value >> shift) & mask) << uint8(bitInByte))
		remaining -= n
		shift += n
		byteOffset++
		bitInByte = 0
	}
}

func readBits(src []byte, bitOffset uint64, width uint8) uint64 {
	byteOffset := bitOffset / 8
	bitInByte := bitOffset % 8
	remaining := width
	shift := uint8(0)
	var value uint64
	for remaining > 0 {
		avail := 8 - uint8(bitInByte)
		n := remaining
		if n > avail {
			n = avail
		}
		mask := uint64(1<<n - 1)
		value |= (uint64(src[byteOffset]>>uint8(bitInByte)) & mask) << shift
		remaining -= n
		shift += n
		byteOffset++
		bitInByte = 0
	}
	return value
}
