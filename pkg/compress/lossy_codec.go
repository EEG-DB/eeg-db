package compress

import "fmt"

const (
	commonCompressDWTLossy = 0x15
	commonCompressDCTLossy = 0x16
)

// EncodeLossyInt16 applies transform-based lossy encoding (DWT or DCT).
func EncodeLossyInt16(samples []int16, codec LossyCodec, sampleRate float64, params LossyParams) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int16 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch codec {
	case LossyCodecDWT:
		p, err := encodeDWTLossyInt16(samples, sampleRate, params)
		return p, commonCompressDWTLossy, err
	case LossyCodecDCT:
		p, err := encodeDCTLossyInt16(samples, sampleRate, params)
		return p, commonCompressDCTLossy, err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", codec.String())
	}
}

// EncodeLossyInt32 applies transform-based lossy encoding for INT24 wire samples.
func EncodeLossyInt32(samples []int32, codec LossyCodec, sampleRate float64, params LossyParams) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int32 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch codec {
	case LossyCodecDWT:
		p, err := encodeDWTLossyInt32(samples, sampleRate, params)
		return p, commonCompressDWTLossy, err
	case LossyCodecDCT:
		p, err := encodeDCTLossyInt32(samples, sampleRate, params)
		return p, commonCompressDCTLossy, err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", codec.String())
	}
}

// DecodeLossyInt16Range decodes a lossy chunk; partial ranges decode the full chunk then slice.
func DecodeLossyInt16Range(payload []byte, algo uint8, numSamples, start, end int) ([]int16, error) {
	var (
		all []int16
		err error
	)
	switch algo {
	case commonCompressDWTLossy:
		all, err = decodeDWTLossyInt16(payload, numSamples)
	case commonCompressDCTLossy:
		all, err = decodeDCTLossyInt16(payload, numSamples)
	default:
		return nil, fmt.Errorf("lossy: unsupported int16 algo %d", algo)
	}
	if err != nil {
		return nil, err
	}
	if start < 0 {
		start = 0
	}
	if end > len(all) {
		end = len(all)
	}
	if start > end {
		return nil, fmt.Errorf("lossy: invalid range [%d:%d)", start, end)
	}
	return all[start:end], nil
}

// DecodeLossyInt32Range decodes a lossy INT24 chunk; partial ranges decode the full chunk then slice.
func DecodeLossyInt32Range(payload []byte, algo uint8, numSamples, start, end int) ([]int32, error) {
	var (
		all []int32
		err error
	)
	switch algo {
	case commonCompressDWTLossy:
		all, err = decodeDWTLossyInt32(payload, numSamples)
	case commonCompressDCTLossy:
		all, err = decodeDCTLossyInt32(payload, numSamples)
	default:
		return nil, fmt.Errorf("lossy: unsupported int32 algo %d", algo)
	}
	if err != nil {
		return nil, err
	}
	if start < 0 {
		start = 0
	}
	if end > len(all) {
		end = len(all)
	}
	if start > end {
		return nil, fmt.Errorf("lossy: invalid range [%d:%d)", start, end)
	}
	return all[start:end], nil
}
