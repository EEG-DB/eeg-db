package compress

import "fmt"

type pcmCandidate struct {
	payload []byte
	algo    uint8
}

func pickSmallestCandidate(candidates []pcmCandidate) ([]byte, uint8, error) {
	if len(candidates) == 0 {
		return nil, 0, fmt.Errorf("no compression candidate produced a payload")
	}
	best := candidates[0]
	for _, c := range candidates[1:] {
		if len(c.payload) < len(best.payload) {
			best = c
		}
	}
	return best.payload, best.algo, nil
}

// EncodeInt16Samples compresses int16 samples with Delta+BitPack + block codec (default: best).
func EncodeInt16Samples(samples []int16) (payload []byte, algo uint8, err error) {
	return EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 0)
}

// EncodeInt16SamplesWithCodec compresses int16 samples (DESIGN §5.4 0x01/0x10/0x11/0x12/0x13).
// sampleRate selects the segment window (segment_duration_sec × rate); 0 uses fallback segment size.
func EncodeInt16SamplesWithCodec(samples []int16, codec BlockCodec, sampleRate float64) (payload []byte, algo uint8, err error) {
	var candidates []pcmCandidate

	if codec != BlockCodecFLAC && codec != BlockCodecWavPack {
		segmentSize := SegmentSamplesForRate(sampleRate)
		delta, err := encodeSegmentedInt16(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := wrapBlock(delta, commonCompressDeltaBitPack, codec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
	}

	if codec == BlockCodecBest {
		if p, err := EncodePredictiveRiceInt16(samples); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressPredictiveRice})
		}
	}

	if codec == BlockCodecFLAC || codec == BlockCodecBest {
		if p, err := encodeFLACInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressFLAC})
		}
	}
	if codec == BlockCodecWavPack || codec == BlockCodecBest {
		if p, err := encodeWavPackInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// DecodeInt16Samples decompresses int16 chunk payload for the given algorithm code.
func DecodeInt16Samples(payload []byte, algo uint8, numSamples int) ([]int16, error) {
	return DecodeInt16SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt16SamplesRange decompresses samples[start:end) from a chunk of numSamples total.
func DecodeInt16SamplesRange(payload []byte, algo uint8, numSamples, start, end int) ([]int16, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return decodeSegmentedInt16Range(payload, numSamples, start, end)
	case commonCompressPredictiveRice:
		return DecodePredictiveRiceInt16Range(payload, numSamples, start, end)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return decodeSegmentedInt16Range(inner, numSamples, start, end)
	case commonCompressFLAC:
		return decodeFLACInt16Range(payload, numSamples, start, end)
	case commonCompressWavPack:
		return decodeWavPackInt16Range(payload, numSamples, start, end)
	default:
		return nil, fmt.Errorf("unsupported int16 compression algo: %d", algo)
	}
}

// EncodeInt32Samples compresses int32 samples (INT24 wire) with Delta+BitPack + block codec.
func EncodeInt32Samples(samples []int32) (payload []byte, algo uint8, err error) {
	return EncodeInt32SamplesWithCodec(samples, BlockCodecBest, 0)
}

// EncodeInt32SamplesWithCodec compresses int32 samples for INT24 storage.
func EncodeInt32SamplesWithCodec(samples []int32, codec BlockCodec, sampleRate float64) (payload []byte, algo uint8, err error) {
	var candidates []pcmCandidate

	if codec != BlockCodecFLAC && codec != BlockCodecWavPack {
		segmentSize := SegmentSamplesForRate(sampleRate)
		delta, err := encodeSegmentedInt32(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := wrapBlock(delta, commonCompressDeltaBitPack, codec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
	}

	if codec == BlockCodecBest {
		if p, err := EncodePredictiveRiceInt32(samples); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressPredictiveRice})
		}
	}

	if codec == BlockCodecFLAC || codec == BlockCodecBest {
		if p, err := encodeFLACInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressFLAC})
		}
	}
	if codec == BlockCodecWavPack || codec == BlockCodecBest {
		if p, err := encodeWavPackInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, commonCompressWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// DecodeInt32Samples decompresses int32 chunk payload for the given algorithm code.
func DecodeInt32Samples(payload []byte, algo uint8, numSamples int) ([]int32, error) {
	return DecodeInt32SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt32SamplesRange decompresses samples[start:end) from a chunk of numSamples total.
func DecodeInt32SamplesRange(payload []byte, algo uint8, numSamples, start, end int) ([]int32, error) {
	switch algo {
	case commonCompressDeltaBitPack:
		return decodeSegmentedInt32Range(payload, numSamples, start, end)
	case commonCompressPredictiveRice:
		return DecodePredictiveRiceInt32Range(payload, numSamples, start, end)
	case commonCompressFrameBitPack:
		return FrameBitPackDecompressInt32Range(payload, numSamples, start, end)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return decodeSegmentedInt32Range(inner, numSamples, start, end)
	case commonCompressFLAC:
		return decodeFLACInt24Range(payload, numSamples, start, end)
	case commonCompressWavPack:
		raw, _, _, err := decodeWavPackRange(payload, numSamples, start, end)
		return raw, err
	default:
		return nil, fmt.Errorf("unsupported int32 compression algo: %d", algo)
	}
}
