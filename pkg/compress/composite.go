package compress

import (
	"encoding/binary"
	"fmt"

	"github.com/pierrec/lz4/v4"
)

const lz4InnerLenSize = 4

// EncodeInt16Samples compresses int16 samples with Delta+BitPack, optionally wrapped in LZ4
// (DESIGN §5.4 CompressAlgo 0x01 or 0x10).
func EncodeInt16Samples(samples []int16) (payload []byte, algo uint8, err error) {
	delta, err := DeltaBitPackCompress(samples)
	if err != nil {
		return nil, 0, err
	}
	return maybeLZ4Wrap(delta, commonCompressDeltaBitPack, commonCompressLZ4)
}

// DecodeInt16Samples decompresses int16 chunk payload for the given algorithm code.
func DecodeInt16Samples(payload []byte, algo uint8, numSamples int) ([]int16, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return DeltaBitPackDecompress(payload, numSamples)
	case commonCompressLZ4:
		delta, err := lz4Unwrap(payload)
		if err != nil {
			return nil, err
		}
		return DeltaBitPackDecompress(delta, numSamples)
	default:
		return nil, fmt.Errorf("unsupported int16 compression algo: %d", algo)
	}
}

// EncodeInt32Samples compresses int32 samples (INT24 wire) with Delta+BitPack + optional LZ4.
func EncodeInt32Samples(samples []int32) (payload []byte, algo uint8, err error) {
	delta, err := DeltaBitPackCompressInt32(samples)
	if err != nil {
		return nil, 0, err
	}
	return maybeLZ4Wrap(delta, commonCompressDeltaBitPack, commonCompressLZ4)
}

// DecodeInt32Samples decompresses int32 chunk payload for the given algorithm code.
func DecodeInt32Samples(payload []byte, algo uint8, numSamples int) ([]int32, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return DeltaBitPackDecompressInt32(payload, numSamples)
	case commonCompressLZ4:
		delta, err := lz4Unwrap(payload)
		if err != nil {
			return nil, err
		}
		return DeltaBitPackDecompressInt32(delta, numSamples)
	default:
		return nil, fmt.Errorf("unsupported int32 compression algo: %d", algo)
	}
}

// Algo codes mirrored from common.Compress* to avoid import cycle.
const (
	commonCompressDeltaBitPack = 0x01
	commonCompressLZ4          = 0x10
)

func maybeLZ4Wrap(inner []byte, deltaAlgo, lz4Algo uint8) ([]byte, uint8, error) {
	lz4Bound := lz4.CompressBlockBound(len(inner))
	buf := make([]byte, lz4InnerLenSize+lz4Bound)
	binary.LittleEndian.PutUint32(buf[:lz4InnerLenSize], uint32(len(inner)))
	n, err := lz4.CompressBlock(inner, buf[lz4InnerLenSize:], nil)
	if err != nil {
		return nil, 0, fmt.Errorf("lz4 compress: %w", err)
	}
	wire := append([]byte(nil), buf[:lz4InnerLenSize+n]...)
	if len(wire) < len(inner) {
		return wire, lz4Algo, nil
	}
	return inner, deltaAlgo, nil
}

func lz4Unwrap(wire []byte) ([]byte, error) {
	if len(wire) < lz4InnerLenSize {
		return nil, fmt.Errorf("lz4 payload too short: %d bytes", len(wire))
	}
	innerLen := int(binary.LittleEndian.Uint32(wire[:lz4InnerLenSize]))
	if innerLen <= 0 {
		return nil, fmt.Errorf("invalid lz4 inner length: %d", innerLen)
	}
	lz4Data := wire[lz4InnerLenSize:]
	dst := make([]byte, innerLen)
	n, err := lz4.UncompressBlock(lz4Data, dst)
	if err != nil {
		return nil, fmt.Errorf("lz4 uncompress: %w", err)
	}
	if n != innerLen {
		return nil, fmt.Errorf("lz4 uncompress size mismatch: got %d want %d", n, innerLen)
	}
	return dst, nil
}
