package compress

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
)

// Gorilla wire: [first value LE 4/8 bytes][bit-packed XOR stream]
// Control bit 0 = same as previous; 1 = XOR payload with leading/trailing metadata.

func GorillaCompressFloat32(samples []float32) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty float32 samples")
	}
	w := newBitWriter()
	w.writeBits(uint64(math.Float32bits(samples[0])), 32)
	prev := math.Float32bits(samples[0])
	for i := 1; i < len(samples); i++ {
		cur := math.Float32bits(samples[i])
		xor := prev ^ cur
		if xor == 0 {
			w.writeBit(0)
		} else {
			w.writeBit(1)
			leading := uint8(bits.LeadingZeros32(xor))
			trailing := uint8(bits.TrailingZeros32(xor))
			if leading >= 32 {
				leading = 31
			}
			w.writeBits(uint64(leading), 5)
			meaningful := 32 - int(leading) - int(trailing)
			if meaningful < 1 {
				meaningful = 1
			}
			if meaningful > 32 {
				meaningful = 32
			}
			w.writeBits(uint64(meaningful), 6)
			shifted := xor >> trailing
			w.writeBits(uint64(shifted), meaningful)
		}
		prev = cur
	}
	return w.bytes(), nil
}

func GorillaDecompressFloat32(data []byte, numSamples int) ([]float32, error) {
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid sample count")
	}
	r := newBitReader(data)
	first, ok := r.readBits(32)
	if !ok {
		return nil, fmt.Errorf("truncated gorilla float32")
	}
	out := make([]float32, numSamples)
	out[0] = math.Float32frombits(uint32(first))
	prev := uint32(first)
	for i := 1; i < numSamples; i++ {
		bit, ok := r.readBit()
		if !ok {
			return nil, fmt.Errorf("truncated gorilla float32 at %d", i)
		}
		if bit == 0 {
			out[i] = math.Float32frombits(prev)
			continue
		}
		leading, ok := r.readBits(5)
		if !ok {
			return nil, fmt.Errorf("truncated leading at %d", i)
		}
		meaningful, ok := r.readBits(6)
		if !ok {
			return nil, fmt.Errorf("truncated meaningful at %d", i)
		}
		m := int(meaningful)
		if m < 1 {
			m = 1
		}
		payload, ok := r.readBits(m)
		if !ok {
			return nil, fmt.Errorf("truncated payload at %d", i)
		}
		trailing := 32 - int(leading) - m
		if trailing < 0 {
			trailing = 0
		}
		xor := uint32(payload) << trailing
		cur := prev ^ xor
		out[i] = math.Float32frombits(cur)
		prev = cur
	}
	return out, nil
}

func GorillaCompressFloat64(samples []float64) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty float64 samples")
	}
	w := newBitWriter()
	w.writeBits(math.Float64bits(samples[0]), 64)
	prev := math.Float64bits(samples[0])
	for i := 1; i < len(samples); i++ {
		cur := math.Float64bits(samples[i])
		xor := prev ^ cur
		if xor == 0 {
			w.writeBit(0)
		} else {
			w.writeBit(1)
			leading := uint8(bits.LeadingZeros64(xor))
			trailing := uint8(bits.TrailingZeros64(xor))
			if leading >= 64 {
				leading = 63
			}
			w.writeBits(uint64(leading), 6)
			meaningful := 64 - int(leading) - int(trailing)
			if meaningful < 1 {
				meaningful = 1
			}
			if meaningful > 64 {
				meaningful = 64
			}
			w.writeBits(uint64(meaningful), 7)
			shifted := xor >> trailing
			w.writeBits(shifted, meaningful)
		}
		prev = cur
	}
	return w.bytes(), nil
}

func GorillaDecompressFloat64(data []byte, numSamples int) ([]float64, error) {
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid sample count")
	}
	r := newBitReader(data)
	first, ok := r.readBits(64)
	if !ok {
		return nil, fmt.Errorf("truncated gorilla float64")
	}
	out := make([]float64, numSamples)
	out[0] = math.Float64frombits(first)
	prev := first
	for i := 1; i < numSamples; i++ {
		bit, ok := r.readBit()
		if !ok {
			return nil, fmt.Errorf("truncated gorilla float64 at %d", i)
		}
		if bit == 0 {
			out[i] = math.Float64frombits(prev)
			continue
		}
		leading, ok := r.readBits(6)
		if !ok {
			return nil, fmt.Errorf("truncated leading at %d", i)
		}
		meaningful, ok := r.readBits(7)
		if !ok {
			return nil, fmt.Errorf("truncated meaningful at %d", i)
		}
		m := int(meaningful)
		if m < 1 {
			m = 1
		}
		payload, ok := r.readBits(m)
		if !ok {
			return nil, fmt.Errorf("truncated payload at %d", i)
		}
		trailing := 64 - int(leading) - m
		if trailing < 0 {
			trailing = 0
		}
		xor := payload << trailing
		cur := prev ^ xor
		out[i] = math.Float64frombits(cur)
		prev = cur
	}
	return out, nil
}

type bitWriter struct {
	buf    []byte
	bitPos uint
}

func newBitWriter() *bitWriter { return &bitWriter{} }

func (w *bitWriter) writeBit(v uint8) {
	w.writeBits(uint64(v&1), 1)
}

func (w *bitWriter) writeBits(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.bitPos%8 == 0 {
			w.buf = append(w.buf, 0)
		}
		byteIdx := w.bitPos / 8
		bit := (v >> uint(i)) & 1
		w.buf[byteIdx] |= byte(bit) << (7 - (w.bitPos % 8))
		w.bitPos++
	}
}

func (w *bitWriter) bytes() []byte {
	if len(w.buf) == 0 {
		return []byte{}
	}
	out := make([]byte, len(w.buf))
	copy(out, w.buf)
	return out
}

type bitReader struct {
	data   []byte
	bitPos uint
}

func newBitReader(data []byte) *bitReader { return &bitReader{data: data} }

func (r *bitReader) readBit() (uint8, bool) {
	v, ok := r.readBits(1)
	return uint8(v), ok
}

func (r *bitReader) readBits(n int) (uint64, bool) {
	var v uint64
	for i := 0; i < n; i++ {
		byteIdx := int(r.bitPos / 8)
		if byteIdx >= len(r.data) {
			return 0, false
		}
		bit := (r.data[byteIdx] >> (7 - (r.bitPos % 8))) & 1
		v = (v << 1) | uint64(bit)
		r.bitPos++
	}
	return v, true
}

// EncodeFloat32Samples applies Gorilla then optional block codec (default: best).
func EncodeFloat32Samples(samples []float32) (payload []byte, algo uint8, err error) {
	return EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat32SamplesWithCodec applies Gorilla XOR + LZ4/Zstd (0x03/0x10/0x11).
func EncodeFloat32SamplesWithCodec(samples []float32, codec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := GorillaCompressFloat32(samples)
	if err != nil {
		return nil, 0, err
	}
	return wrapBlock(inner, commonCompressGorilla, codec)
}

func DecodeFloat32Samples(payload []byte, algo uint8, numSamples int) ([]float32, error) {
	switch algo {
	case commonCompressGorilla:
		return GorillaDecompressFloat32(payload, numSamples)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return GorillaDecompressFloat32(inner, numSamples)
	default:
		return nil, fmt.Errorf("unsupported float32 compression algo: %d", algo)
	}
}

func EncodeFloat64Samples(samples []float64) (payload []byte, algo uint8, err error) {
	return EncodeFloat64SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat64SamplesWithCodec applies Gorilla XOR + LZ4/Zstd.
func EncodeFloat64SamplesWithCodec(samples []float64, codec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := GorillaCompressFloat64(samples)
	if err != nil {
		return nil, 0, err
	}
	return wrapBlock(inner, commonCompressGorilla, codec)
}

func DecodeFloat64Samples(payload []byte, algo uint8, numSamples int) ([]float64, error) {
	switch algo {
	case commonCompressGorilla:
		return GorillaDecompressFloat64(payload, numSamples)
	case commonCompressLZ4, commonCompressZstd:
		inner, err := unwrapBlock(payload, algo)
		if err != nil {
			return nil, err
		}
		return GorillaDecompressFloat64(inner, numSamples)
	default:
		return nil, fmt.Errorf("unsupported float64 compression algo: %d", algo)
	}
}

// Raw float32 decode for legacy chunks.
func DecodeFloat32Raw(data []byte, n int) ([]float32, error) {
	if len(data) != n*4 {
		return nil, fmt.Errorf("float32 raw size mismatch")
	}
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}

