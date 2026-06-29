package compress

import (
	"encoding/binary"
	"fmt"
)

const predictiveRiceMagic = "ERCE"
const predictiveRicePartitionSize = 256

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
	v1 := encodePredictiveRiceV1(samples[0], residuals, maxK)
	v2 := encodePredictiveRiceV2(samples[0], residuals, maxK, predictiveRicePartitionSize)
	if len(v2) > 0 && len(v2) < len(v1) {
		return v2, nil
	}
	return v1, nil
}

func encodePredictiveRiceV1(first int32, residuals []uint64, maxK uint8) []byte {
	k := chooseRiceK(residuals, maxK)

	bw := riceBitWriter{}
	for _, v := range residuals {
		writeRiceCode(&bw, v, k)
	}

	out := make([]byte, 12, 12+len(bw.bytes()))
	copy(out[:4], predictiveRiceMagic)
	out[4] = 1 // wire version
	out[5] = k
	binary.LittleEndian.PutUint32(out[8:12], uint32(first))
	out = append(out, bw.bytes()...)
	return out
}

func encodePredictiveRiceV2(first int32, residuals []uint64, maxK uint8, partSize int) []byte {
	if len(residuals) == 0 || partSize <= 0 {
		return nil
	}
	parts := (len(residuals) + partSize - 1) / partSize
	if parts > 0xFFFF || partSize > 0xFFFF {
		return nil
	}

	out := make([]byte, 16)
	copy(out[:4], predictiveRiceMagic)
	out[4] = 2
	binary.LittleEndian.PutUint32(out[8:12], uint32(first))
	binary.LittleEndian.PutUint16(out[12:14], uint16(partSize))
	binary.LittleEndian.PutUint16(out[14:16], uint16(parts))

	for i := 0; i < len(residuals); i += partSize {
		end := i + partSize
		if end > len(residuals) {
			end = len(residuals)
		}
		part := residuals[i:end]
		k := chooseRiceK(part, maxK)
		bw := riceBitWriter{}
		for _, v := range part {
			writeRiceCode(&bw, v, k)
		}
		bits := bw.bytes()
		if len(bits) > int(^uint32(0)) {
			return nil
		}
		hdr := make([]byte, 8)
		binary.LittleEndian.PutUint16(hdr[0:2], uint16(len(part)))
		hdr[2] = k
		binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(bits)))
		out = append(out, hdr...)
		out = append(out, bits...)
	}
	return out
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
	switch payload[4] {
	case 1:
		return decodePredictiveRiceV1(payload, numSamples, start, end)
	case 2:
		return decodePredictiveRiceV2(payload, numSamples, start, end)
	default:
		return nil, fmt.Errorf("unsupported predictive rice version: %d", payload[4])
	}
}

func decodePredictiveRiceV1(payload []byte, numSamples, start, end int) ([]int32, error) {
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

func decodePredictiveRiceV2(payload []byte, numSamples, start, end int) ([]int32, error) {
	if len(payload) < 16 {
		return nil, fmt.Errorf("partitioned predictive rice payload too short")
	}
	first := int32(binary.LittleEndian.Uint32(payload[8:12]))
	partSize := int(binary.LittleEndian.Uint16(payload[12:14]))
	parts := int(binary.LittleEndian.Uint16(payload[14:16]))
	if partSize <= 0 || parts <= 0 {
		return nil, fmt.Errorf("invalid partitioned predictive rice header")
	}

	all := make([]int32, numSamples)
	all[0] = first
	sample := 1
	off := 16
	for p := 0; p < parts; p++ {
		if off+8 > len(payload) {
			return nil, fmt.Errorf("partitioned predictive rice header truncated")
		}
		count := int(binary.LittleEndian.Uint16(payload[off : off+2]))
		k := payload[off+2]
		byteLen := int(binary.LittleEndian.Uint32(payload[off+4 : off+8]))
		off += 8
		if count <= 0 || count > partSize {
			return nil, fmt.Errorf("invalid partitioned predictive rice count: %d", count)
		}
		if off+byteLen > len(payload) {
			return nil, fmt.Errorf("partitioned predictive rice payload truncated")
		}
		br := riceBitReader{data: payload[off : off+byteLen]}
		for i := 0; i < count; i++ {
			if sample >= numSamples {
				return nil, fmt.Errorf("partitioned predictive rice has too many samples")
			}
			mapped, err := readRiceCode(&br, k)
			if err != nil {
				return nil, err
			}
			pred := int64(all[sample-1])
			if sample > 1 {
				pred = 2*int64(all[sample-1]) - int64(all[sample-2])
			}
			all[sample] = int32(pred + zigZagDecode64(mapped))
			sample++
		}
		off += byteLen
	}
	if sample != numSamples {
		return nil, fmt.Errorf("partitioned predictive rice decoded %d samples, want %d", sample, numSamples)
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
