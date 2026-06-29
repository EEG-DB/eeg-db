package compress

import (
	"encoding/binary"
	"fmt"
	"sync"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

const blockInnerLenSize = 4

// Algo codes mirrored from common.Compress* to avoid import cycle.
const (
	commonCompressNone             = 0x00
	commonCompressDeltaBitPack     = 0x01
	commonCompressDeltaOfDeltaS8b  = 0x02
	commonCompressGorilla          = 0x03
	commonCompressRLE              = 0x04
	commonCompressFrameBitPack     = 0x05
	commonCompressLZ4              = 0x10
	commonCompressZstd             = 0x11
	commonCompressFLAC             = 0x12
	commonCompressWavPack          = 0x13
	commonCompressMultiChannelFLAC = 0x14
	commonCompressPredictiveRice   = 0x17
	commonCompressMultiChannelRice = 0x18
	commonCompressGraphRice        = 0x19
)

var (
	zstdEnc  *zstd.Encoder
	zstdDec  *zstd.Decoder
	zstdOnce sync.Once
)

func initZstd() {
	zstdOnce.Do(func() {
		var err error
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
		if err != nil {
			panic(fmt.Sprintf("zstd encoder: %v", err))
		}
		zstdDec, err = zstd.NewReader(nil)
		if err != nil {
			panic(fmt.Sprintf("zstd decoder: %v", err))
		}
	})
}

// wrapBlock applies the configured secondary compressor over signal-level payload.
func wrapBlock(inner []byte, signalAlgo uint8, codec BlockCodec) ([]byte, uint8, error) {
	switch codec {
	case BlockCodecLZ4:
		return wrapLZ4(inner, signalAlgo)
	case BlockCodecZstd:
		return wrapZstd(inner, signalAlgo)
	case BlockCodecBest:
		bestPayload := inner
		bestAlgo := signalAlgo

		if lz4Payload, lz4Algo, err := wrapLZ4(inner, signalAlgo); err == nil && len(lz4Payload) < len(bestPayload) {
			bestPayload, bestAlgo = lz4Payload, lz4Algo
		}
		if zstdPayload, zstdAlgo, err := wrapZstd(inner, signalAlgo); err == nil && len(zstdPayload) < len(bestPayload) {
			bestPayload, bestAlgo = zstdPayload, zstdAlgo
		}
		return bestPayload, bestAlgo, nil
	default:
		return inner, signalAlgo, nil
	}
}

func wrapLZ4(inner []byte, signalAlgo uint8) ([]byte, uint8, error) {
	lz4Bound := lz4.CompressBlockBound(len(inner))
	buf := make([]byte, blockInnerLenSize+lz4Bound)
	binary.LittleEndian.PutUint32(buf[:blockInnerLenSize], uint32(len(inner)))
	n, err := lz4.CompressBlock(inner, buf[blockInnerLenSize:], nil)
	if err != nil {
		return nil, 0, fmt.Errorf("lz4 compress: %w", err)
	}
	wire := append([]byte(nil), buf[:blockInnerLenSize+n]...)
	if len(wire) < len(inner) {
		return wire, commonCompressLZ4, nil
	}
	return inner, signalAlgo, nil
}

func wrapZstd(inner []byte, signalAlgo uint8) ([]byte, uint8, error) {
	initZstd()
	compressed := zstdEnc.EncodeAll(inner, nil)
	wire := make([]byte, blockInnerLenSize+len(compressed))
	binary.LittleEndian.PutUint32(wire[:blockInnerLenSize], uint32(len(inner)))
	copy(wire[blockInnerLenSize:], compressed)
	if len(wire) < len(inner) {
		return wire, commonCompressZstd, nil
	}
	return inner, signalAlgo, nil
}

func unwrapBlock(wire []byte, algo uint8) ([]byte, error) {
	switch algo {
	case commonCompressLZ4:
		return lz4Unwrap(wire)
	case commonCompressZstd:
		return zstdUnwrap(wire)
	default:
		return nil, fmt.Errorf("unsupported block compression algo: %d", algo)
	}
}

func lz4Unwrap(wire []byte) ([]byte, error) {
	if len(wire) < blockInnerLenSize {
		return nil, fmt.Errorf("lz4 payload too short: %d bytes", len(wire))
	}
	innerLen := int(binary.LittleEndian.Uint32(wire[:blockInnerLenSize]))
	if innerLen <= 0 {
		return nil, fmt.Errorf("invalid lz4 inner length: %d", innerLen)
	}
	lz4Data := wire[blockInnerLenSize:]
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

func zstdUnwrap(wire []byte) ([]byte, error) {
	initZstd()
	if len(wire) < blockInnerLenSize {
		return nil, fmt.Errorf("zstd payload too short: %d bytes", len(wire))
	}
	innerLen := int(binary.LittleEndian.Uint32(wire[:blockInnerLenSize]))
	if innerLen <= 0 {
		return nil, fmt.Errorf("invalid zstd inner length: %d", innerLen)
	}
	zstdData := wire[blockInnerLenSize:]
	dst, err := zstdDec.DecodeAll(zstdData, make([]byte, 0, innerLen))
	if err != nil {
		return nil, fmt.Errorf("zstd uncompress: %w", err)
	}
	if len(dst) != innerLen {
		return nil, fmt.Errorf("zstd uncompress size mismatch: got %d want %d", len(dst), innerLen)
	}
	return dst, nil
}
