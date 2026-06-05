package compress

import "fmt"

// EncodeInt16Samples compresses int16 samples with Delta+BitPack + block codec (default: best).
func EncodeInt16Samples(samples []int16) (payload []byte, algo uint8, err error) {
	return EncodeInt16SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeInt16SamplesWithCodec compresses int16 samples (DESIGN §5.4 0x01/0x10/0x11).
func EncodeInt16SamplesWithCodec(samples []int16, codec BlockCodec) (payload []byte, algo uint8, err error) {
	delta, err := encodeSegmentedInt16(samples, defaultSegmentSamples)
	if err != nil {
		return nil, 0, err
	}
	return wrapBlock(delta, commonCompressDeltaBitPack, codec)
}

// DecodeInt16Samples decompresses int16 chunk payload for the given algorithm code.
func DecodeInt16Samples(payload []byte, algo uint8, numSamples int) ([]int16, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return decodeSegmentedInt16(payload, numSamples)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return decodeSegmentedInt16(inner, numSamples)
	default:
		return nil, fmt.Errorf("unsupported int16 compression algo: %d", algo)
	}
}

// EncodeInt32Samples compresses int32 samples (INT24 wire) with Delta+BitPack + block codec.
func EncodeInt32Samples(samples []int32) (payload []byte, algo uint8, err error) {
	return EncodeInt32SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeInt32SamplesWithCodec compresses int32 samples for INT24 storage.
func EncodeInt32SamplesWithCodec(samples []int32, codec BlockCodec) (payload []byte, algo uint8, err error) {
	delta, err := encodeSegmentedInt32(samples, defaultSegmentSamples)
	if err != nil {
		return nil, 0, err
	}
	return wrapBlock(delta, commonCompressDeltaBitPack, codec)
}

// DecodeInt32Samples decompresses int32 chunk payload for the given algorithm code.
func DecodeInt32Samples(payload []byte, algo uint8, numSamples int) ([]int32, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return decodeSegmentedInt32(payload, numSamples)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return decodeSegmentedInt32(inner, numSamples)
	default:
		return nil, fmt.Errorf("unsupported int32 compression algo: %d", algo)
	}
}
