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
	// BlockCodecBest picks the smallest of signal-only, LZ4, and Zstd payloads.
	BlockCodecBest
)

// ParseBlockCodec parses a config string (lz4|zstd|best).
func ParseBlockCodec(s string) (BlockCodec, error) {
	switch s {
	case "", "best":
		return BlockCodecBest, nil
	case "lz4":
		return BlockCodecLZ4, nil
	case "zstd":
		return BlockCodecZstd, nil
	default:
		return BlockCodecBest, fmt.Errorf("unknown block codec %q (want lz4|zstd|best)", s)
	}
}

func (c BlockCodec) String() string {
	switch c {
	case BlockCodecLZ4:
		return "lz4"
	case BlockCodecZstd:
		return "zstd"
	default:
		return "best"
	}
}
