package compress

import "fmt"

// BlockCodec selects the optional secondary block compressor applied after
// signal-level encoding (Delta+BitPack, Gorilla, etc.). DESIGN §6.1 Level 2.
type BlockCodec int

const (
	// BlockCodecLZ4 favors encode/decode speed (L0 hot flush).
	BlockCodecLZ4 BlockCodec = iota
	// BlockCodecZstd favors compression ratio (L1+ cold data).
	BlockCodecZstd
	// BlockCodecFLAC uses FLAC lossless PCM encoding.
	BlockCodecFLAC
	// BlockCodecWavPack uses WavPack lossless PCM encoding.
	BlockCodecWavPack
	// BlockCodecBest picks the smallest payload among all supported codecs.
	BlockCodecBest
)

// ParseBlockCodec parses a config string (lz4|zstd|flac|wavpack|best).
func ParseBlockCodec(s string) (BlockCodec, error) {
	switch s {
	case "", "best":
		return BlockCodecBest, nil
	case "lz4":
		return BlockCodecLZ4, nil
	case "zstd":
		return BlockCodecZstd, nil
	case "flac":
		return BlockCodecFLAC, nil
	case "wavpack":
		return BlockCodecWavPack, nil
	default:
		return BlockCodecBest, fmt.Errorf("unknown block codec %q (want lz4|zstd|flac|wavpack|best)", s)
	}
}

func (c BlockCodec) String() string {
	switch c {
	case BlockCodecLZ4:
		return "lz4"
	case BlockCodecZstd:
		return "zstd"
	case BlockCodecFLAC:
		return "flac"
	case BlockCodecWavPack:
		return "wavpack"
	default:
		return "best"
	}
}

// ValidBlockCodec reports whether c is a known block codec selector.
func ValidBlockCodec(c BlockCodec) bool {
	return c >= BlockCodecLZ4 && c <= BlockCodecBest
}
