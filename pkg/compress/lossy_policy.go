package compress

import "fmt"

// LossyCodec selects transform-based lossy signal encoding (DESIGN §6.5).
type LossyCodec int

const (
	LossyCodecNone LossyCodec = iota
	LossyCodecDWT
	LossyCodecDCT
)

// LossyParams tunes transform-based lossy codecs.
type LossyParams struct {
	DWTLevels          int     // Haar decomposition levels (default 3)
	DWTThresholdRatio  float64 // zero details with |c| < ratio*max|detail| (default 0.05)
	DCTKeepRatio       float64 // fraction of DCT coefficients kept by magnitude (default 0.15)
}

func DefaultLossyParams() LossyParams {
	return LossyParams{
		DWTLevels:         3,
		DWTThresholdRatio: 0.05,
		DCTKeepRatio:      0.15,
	}
}

// ParseLossyCodec parses import_lossy_codec config (""|none|dwt|dct).
func ParseLossyCodec(s string) (LossyCodec, error) {
	switch s {
	case "", "none", "off":
		return LossyCodecNone, nil
	case "dwt":
		return LossyCodecDWT, nil
	case "dct":
		return LossyCodecDCT, nil
	default:
		return LossyCodecNone, fmt.Errorf("unknown lossy codec %q (want none|dwt|dct)", s)
	}
}

func (c LossyCodec) String() string {
	switch c {
	case LossyCodecDWT:
		return "dwt"
	case LossyCodecDCT:
		return "dct"
	default:
		return "none"
	}
}
