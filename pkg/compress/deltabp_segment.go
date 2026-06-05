package compress

import (
	"encoding/binary"
	"fmt"
)

// Segmented delta+bitpack wire (algo 0x01 when sample count exceeds segment size):
//   magic "EDBS" | u32 segment_count | repeat: u32 num_samples | deltabp_blob
// Short windows prevent one large delta from widening bit-width across an entire block.

const (
	segmentMagic          = "EDBS"
	defaultSegmentSamples = 250 // ~1s at 250Hz; matches legacy 1s SSTable chunks
)

func isSegmentedDeltaPayload(data []byte) bool {
	return len(data) >= 8 && string(data[:4]) == segmentMagic
}

func int16DeltaBlobLen(blob []byte, numSamples int) (int, error) {
	if numSamples <= 0 {
		return 0, fmt.Errorf("invalid segment samples: %d", numSamples)
	}
	if numSamples == 1 {
		if len(blob) < 3 {
			return 0, fmt.Errorf("int16 deltabp too short for 1 sample")
		}
		return 3, nil
	}
	if len(blob) < 3 {
		return 0, fmt.Errorf("int16 deltabp header too short")
	}
	bitWidth := blob[2]
	packedBits := uint64(bitWidth) * uint64(numSamples-1)
	packedLen := int((packedBits + 7) / 8)
	return 3 + packedLen, nil
}

func int32DeltaBlobLen(blob []byte, numSamples int) (int, error) {
	if numSamples <= 0 {
		return 0, fmt.Errorf("invalid segment samples: %d", numSamples)
	}
	if numSamples == 1 {
		if len(blob) < 5 {
			return 0, fmt.Errorf("int32 deltabp too short for 1 sample")
		}
		return 5, nil
	}
	if len(blob) < 5 {
		return 0, fmt.Errorf("int32 deltabp header too short")
	}
	bitWidth := blob[4]
	packedBits := uint64(bitWidth) * uint64(numSamples-1)
	packedLen := int((packedBits + 7) / 8)
	return 5 + packedLen, nil
}

func encodeSegmentedInt16(samples []int16, segmentSize int) ([]byte, error) {
	if segmentSize <= 1 {
		segmentSize = defaultSegmentSamples
	}
	if len(samples) <= segmentSize {
		return DeltaBitPackCompress(samples)
	}

	type piece struct {
		n    uint32
		blob []byte
	}
	var parts []piece
	for off := 0; off < len(samples); {
		end := off + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		blob, err := DeltaBitPackCompress(samples[off:end])
		if err != nil {
			return nil, err
		}
		parts = append(parts, piece{n: uint32(end - off), blob: blob})
		off = end
	}

	size := 8
	for _, p := range parts {
		size += 4 + len(p.blob)
	}
	out := make([]byte, 0, size)
	out = append(out, segmentMagic...)
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(parts)))
	out = append(out, cnt[:]...)
	for _, p := range parts {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], p.n)
		out = append(out, n[:]...)
		out = append(out, p.blob...)
	}
	return out, nil
}

func decodeSegmentedInt16(data []byte, numSamples int) ([]int16, error) {
	if !isSegmentedDeltaPayload(data) {
		return DeltaBitPackDecompress(data, numSamples)
	}
	segCount := int(binary.LittleEndian.Uint32(data[4:8]))
	off := 8
	out := make([]int16, 0, numSamples)
	for i := 0; i < segCount; i++ {
		if off+4 > len(data) {
			return nil, fmt.Errorf("segment %d header truncated", i)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		blen, err := int16DeltaBlobLen(data[off:], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", i, err)
		}
		if off+blen > len(data) {
			return nil, fmt.Errorf("segment %d blob truncated", i)
		}
		seg, err := DeltaBitPackDecompress(data[off:off+blen], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d decompress: %w", i, err)
		}
		out = append(out, seg...)
		off += blen
	}
	if len(out) != numSamples {
		return nil, fmt.Errorf("segmented decode length mismatch: got %d want %d", len(out), numSamples)
	}
	return out, nil
}

func encodeSegmentedInt32(samples []int32, segmentSize int) ([]byte, error) {
	if segmentSize <= 1 {
		segmentSize = defaultSegmentSamples
	}
	if len(samples) <= segmentSize {
		return DeltaBitPackCompressInt32(samples)
	}

	type piece struct {
		n    uint32
		blob []byte
	}
	var parts []piece
	for off := 0; off < len(samples); {
		end := off + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		blob, err := DeltaBitPackCompressInt32(samples[off:end])
		if err != nil {
			return nil, err
		}
		parts = append(parts, piece{n: uint32(end - off), blob: blob})
		off = end
	}

	size := 8
	for _, p := range parts {
		size += 4 + len(p.blob)
	}
	out := make([]byte, 0, size)
	out = append(out, segmentMagic...)
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(parts)))
	out = append(out, cnt[:]...)
	for _, p := range parts {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], p.n)
		out = append(out, n[:]...)
		out = append(out, p.blob...)
	}
	return out, nil
}

func decodeSegmentedInt32(data []byte, numSamples int) ([]int32, error) {
	if !isSegmentedDeltaPayload(data) {
		return DeltaBitPackDecompressInt32(data, numSamples)
	}
	segCount := int(binary.LittleEndian.Uint32(data[4:8]))
	off := 8
	out := make([]int32, 0, numSamples)
	for i := 0; i < segCount; i++ {
		if off+4 > len(data) {
			return nil, fmt.Errorf("segment %d header truncated", i)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		blen, err := int32DeltaBlobLen(data[off:], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", i, err)
		}
		if off+blen > len(data) {
			return nil, fmt.Errorf("segment %d blob truncated", i)
		}
		seg, err := DeltaBitPackDecompressInt32(data[off:off+blen], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d decompress: %w", i, err)
		}
		out = append(out, seg...)
		off += blen
	}
	if len(out) != numSamples {
		return nil, fmt.Errorf("segmented decode length mismatch: got %d want %d", len(out), numSamples)
	}
	return out, nil
}
