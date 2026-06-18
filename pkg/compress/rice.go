package compress

import (
	"encoding/binary"
	"fmt"
)

const predictiveRiceMagic = "ERCE"

func EncodePredictiveRiceInt16(samples []int16) ([]byte, error) {
	values := make([]int32, len(samples))
	for i, v := range samples {
		values[i] = int32(v)
	}
	return encodePredictiveRice(values, 16)
}

func DecodePredictiveRiceInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	values, err := decodePredictiveRice(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out, nil
}

func EncodePredictiveRiceInt32(samples []int32) ([]byte, error) {
	return encodePredictiveRice(samples, 31)
}

func DecodePredictiveRiceInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodePredictiveRice(payload, numSamples, start, end)
}

func encodePredictiveRice(samples []int32, maxK uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty predictive rice samples")
	}
	residuals := predictiveRiceResiduals(samples)
	k := chooseRiceK(residuals, maxK)

	bw := riceBitWriter{}
	for _, v := range residuals {
		writeRiceCode(&bw, v, k)
	}

	out := make([]byte, 12, 12+len(bw.bytes()))
	copy(out[:4], predictiveRiceMagic)
	out[4] = 1 // wire version
	out[5] = k
	binary.LittleEndian.PutUint32(out[8:12], uint32(samples[0]))
	out = append(out, bw.bytes()...)
	return out, nil
}

func decodePredictiveRice(payload []byte, numSamples, start, end int) ([]int32, error) {
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if numSamples == 0 {
		return nil, nil
	}
	if len(payload) < 12 || string(payload[:4]) != predictiveRiceMagic {
		return nil, fmt.Errorf("invalid predictive rice payload")
	}
	if payload[4] != 1 {
		return nil, fmt.Errorf("unsupported predictive rice version: %d", payload[4])
	}
	k := payload[5]
	first := int32(binary.LittleEndian.Uint32(payload[8:12]))
	all := make([]int32, numSamples)
	all[0] = first
	if numSamples > 1 {
		br := riceBitReader{data: payload[12:]}
		for i := 1; i < numSamples; i++ {
			mapped, err := readRiceCode(&br, k)
			if err != nil {
				return nil, err
			}
			pred := int64(all[i-1])
			if i > 1 {
				pred = 2*int64(all[i-1]) - int64(all[i-2])
			}
			all[i] = int32(pred + zigZagDecode64(mapped))
		}
	}
	return all[start:end], nil
}

func predictiveRiceResiduals(samples []int32) []uint64 {
	if len(samples) <= 1 {
		return nil
	}
	out := make([]uint64, 0, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		pred := int64(samples[i-1])
		if i > 1 {
			pred = 2*int64(samples[i-1]) - int64(samples[i-2])
		}
		out = append(out, zigZagEncode64(int64(samples[i])-pred))
	}
	return out
}

func chooseRiceK(values []uint64, maxK uint8) uint8 {
	var bestK uint8
	bestBits := uint64(^uint64(0))
	for k := uint8(0); k <= maxK; k++ {
		bits := uint64(0)
		for _, v := range values {
			bits += (v >> k) + 1 + uint64(k)
			if bits >= bestBits {
				break
			}
		}
		if bits < bestBits {
			bestBits = bits
			bestK = k
		}
	}
	return bestK
}

func writeRiceCode(bw *riceBitWriter, v uint64, k uint8) {
	q := v >> k
	for i := uint64(0); i < q; i++ {
		bw.writeBit(false)
	}
	bw.writeBit(true)
	if k == 0 {
		return
	}
	rem := v & ((uint64(1) << k) - 1)
	for i := uint8(0); i < k; i++ {
		bw.writeBit((rem & (uint64(1) << i)) != 0)
	}
}

func readRiceCode(br *riceBitReader, k uint8) (uint64, error) {
	q := uint64(0)
	for {
		b, err := br.readBit()
		if err != nil {
			return 0, err
		}
		if b {
			break
		}
		q++
	}
	rem := uint64(0)
	for i := uint8(0); i < k; i++ {
		b, err := br.readBit()
		if err != nil {
			return 0, err
		}
		if b {
			rem |= uint64(1) << i
		}
	}
	return (q << k) | rem, nil
}

func zigZagEncode64(v int64) uint64 {
	return uint64(v<<1) ^ uint64(v>>63)
}

func zigZagDecode64(v uint64) int64 {
	return int64(v>>1) ^ -int64(v&1)
}

type riceBitWriter struct {
	buf []byte
	cur byte
	n   uint8
}

func (w *riceBitWriter) writeBit(v bool) {
	if v {
		w.cur |= 1 << w.n
	}
	w.n++
	if w.n == 8 {
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.n = 0
	}
}

func (w *riceBitWriter) bytes() []byte {
	if w.n == 0 {
		return w.buf
	}
	return append(w.buf, w.cur)
}

type riceBitReader struct {
	data []byte
	pos  int
	n    uint8
}

func (r *riceBitReader) readBit() (bool, error) {
	if r.pos >= len(r.data) {
		return false, fmt.Errorf("predictive rice bitstream truncated")
	}
	b := (r.data[r.pos] & (1 << r.n)) != 0
	r.n++
	if r.n == 8 {
		r.pos++
		r.n = 0
	}
	return b, nil
}
