package compress

import (
	"fmt"
	"math"
)

const sqrt2 = 1.4142135623730951

func encodeDWTLossyInt16(samples []int16, sampleRate float64, params LossyParams) ([]byte, error) {
	return encodeDWTLossy(samplesToFloat64(samples), sampleRate, params)
}

func encodeDWTLossyInt32(samples []int32, sampleRate float64, params LossyParams) ([]byte, error) {
	return encodeDWTLossy(int32ToFloat64(samples), sampleRate, params)
}

func decodeDWTLossyInt16(wire []byte, numSamples int) ([]int16, error) {
	f, err := decodeDWTLossy(wire, numSamples)
	if err != nil {
		return nil, err
	}
	return float64ToInt16(f), nil
}

func decodeDWTLossyInt32(wire []byte, numSamples int) ([]int32, error) {
	f, err := decodeDWTLossy(wire, numSamples)
	if err != nil {
		return nil, err
	}
	return float64ToInt32(f), nil
}

func encodeDWTLossy(samples []float64, sampleRate float64, params LossyParams) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("dwt: empty samples")
	}
	levels := params.DWTLevels
	if levels <= 0 {
		levels = DefaultLossyParams().DWTLevels
	}
	thr := params.DWTThresholdRatio
	if thr <= 0 {
		thr = DefaultLossyParams().DWTThresholdRatio
	}
	segSize := SegmentSamplesForRate(sampleRate)
	segSize = nextPow2(segSize)
	if segSize < 8 {
		segSize = 8
	}
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}

	segments := make([][]int16, 0)
	for start := 0; start < len(samples); start += segSize {
		end := start + segSize
		if end > len(samples) {
			end = len(samples)
		}
		seg := append([]float64(nil), samples[start:end]...)
		padded, _ := padPow2(seg)
		flat, approxLen := dwtHaarForward(padded, levels)
		dwtThresholdFlat(flat, approxLen, levels, thr)
		scale := coeffsMaxAbs(flat)
		segments = append(segments, packSegmentWithScale(flat, scale))
	}

	hdr := lossyWireHeader{
		NumSamples:  uint32(len(samples)),
		SampleRate:  rate,
		SegmentSize: uint32(segSize),
		Levels:      uint8(levels),
		Method:      lossyMethodDWT,
		ParamPermil: floatToPermil(thr),
	}
	return encodeLossyWire(hdr, segments)
}

func decodeDWTLossy(wire []byte, numSamples int) ([]float64, error) {
	hdr, segments, err := decodeLossyWire(wire)
	if err != nil {
		return nil, err
	}
	if int(hdr.NumSamples) != numSamples {
		return nil, fmt.Errorf("dwt: sample count mismatch %d vs %d", hdr.NumSamples, numSamples)
	}
	if hdr.Method != lossyMethodDWT {
		return nil, fmt.Errorf("dwt: wrong method %d", hdr.Method)
	}
	levels := int(hdr.Levels)
	segSize := int(hdr.SegmentSize)

	out := make([]float64, 0, numSamples)
	for _, q := range segments {
		scale, coeffs, err := unpackSegmentScale(q)
		if err != nil {
			return nil, err
		}
		flat := dequantizeCoeffsWithScale(coeffs, scale)
		approxLen := len(flat) >> levels
		if approxLen < 1 {
			approxLen = 1
		}
		seg := dwtHaarInverse(flat, approxLen, levels)
		take := segSize
		if take > len(seg) {
			take = len(seg)
		}
		if len(out)+take > numSamples {
			take = numSamples - len(out)
		}
		out = append(out, seg[:take]...)
	}
	if len(out) < numSamples {
		out = append(out, make([]float64, numSamples-len(out))...)
	}
	return out[:numSamples], nil
}

func dwtHaarForward(data []float64, levels int) ([]float64, int) {
	approx := append([]float64(nil), data...)
	var finestFirst [][]float64
	for lv := 0; lv < levels && len(approx) >= 2; lv++ {
		a, d := haarSplit(approx)
		finestFirst = append(finestFirst, d)
		approx = a
	}
	approxLen := len(approx)
	flat := append([]float64(nil), approx...)
	for i := len(finestFirst) - 1; i >= 0; i-- {
		flat = append(flat, finestFirst[i]...)
	}
	return flat, approxLen
}

func dwtHaarInverse(flat []float64, approxLen, levels int) []float64 {
	if levels <= 0 || len(flat) == 0 {
		return flat
	}
	approx := append([]float64(nil), flat[:approxLen]...)
	pos := approxLen
	details := make([][]float64, levels)
	for i := 0; i < levels; i++ {
		dlen := approxLen << i
		if pos+dlen > len(flat) {
			dlen = len(flat) - pos
		}
		details[levels-1-i] = append([]float64(nil), flat[pos:pos+dlen]...)
		pos += dlen
	}
	for i := levels - 1; i >= 0; i-- {
		approx = haarMerge(approx, details[i])
	}
	return approx
}

func haarSplit(data []float64) (approx, detail []float64) {
	half := len(data) / 2
	approx = make([]float64, half)
	detail = make([]float64, half)
	for i := 0; i < half; i++ {
		a := data[2*i]
		b := data[2*i+1]
		approx[i] = (a + b) / sqrt2
		detail[i] = (a - b) / sqrt2
	}
	return approx, detail
}

func haarMerge(approx, detail []float64) []float64 {
	n := len(approx) * 2
	out := make([]float64, n)
	for i := 0; i < len(approx); i++ {
		a := approx[i]
		d := detail[i]
		out[2*i] = (a + d) / sqrt2
		out[2*i+1] = (a - d) / sqrt2
	}
	return out
}

func dwtThresholdFlat(flat []float64, approxLen, levels int, ratio float64) {
	pos := approxLen
	for i := 0; i < levels; i++ {
		dlen := approxLen << i
		if pos+dlen > len(flat) {
			dlen = len(flat) - pos
		}
		maxAbs := 0.0
		for j := pos; j < pos+dlen; j++ {
			v := math.Abs(flat[j])
			if v > maxAbs {
				maxAbs = v
			}
		}
		t := ratio * maxAbs
		for j := pos; j < pos+dlen; j++ {
			if math.Abs(flat[j]) < t {
				flat[j] = 0
			}
		}
		pos += dlen
	}
}

func padPow2(seg []float64) ([]float64, int) {
	n := len(seg)
	p := nextPow2(n)
	if p == n {
		return seg, 0
	}
	out := make([]float64, p)
	copy(out, seg)
	for i := n; i < p; i++ {
		out[i] = out[2*n-i-1]
	}
	return out, p - n
}

func coeffsMaxAbs(c []float64) float64 {
	m := 0.0
	for _, v := range c {
		av := math.Abs(v)
		if av > m {
			m = av
		}
	}
	if m == 0 {
		return 1
	}
	return m
}

func packSegmentWithScale(flat []float64, scale float64) []int16 {
	q := quantizeCoeffs(flat, scale)
	out := make([]int16, 2+len(q))
	bits := math.Float32bits(float32(scale))
	out[0] = int16(bits)
	out[1] = int16(bits >> 16)
	copy(out[2:], q)
	return out
}

func unpackSegmentScale(seg []int16) (scale float64, coeffs []int16, err error) {
	if len(seg) < 2 {
		return 0, nil, fmt.Errorf("dwt: segment too short")
	}
	bits := uint32(uint16(seg[0])) | uint32(uint16(seg[1]))<<16
	scale = float64(math.Float32frombits(bits))
	if scale == 0 {
		scale = 1
	}
	return scale, seg[2:], nil
}

func quantizeCoeffs(c []float64, scale float64) []int16 {
	out := make([]int16, len(c))
	for i, v := range c {
		q := int(math.Round(v / scale * 32767))
		if q > 32767 {
			q = 32767
		}
		if q < -32768 {
			q = -32768
		}
		out[i] = int16(q)
	}
	return out
}

func dequantizeCoeffsWithScale(q []int16, scale float64) []float64 {
	out := make([]float64, len(q))
	for i, v := range q {
		out[i] = float64(v) / 32767.0 * scale
	}
	return out
}

func samplesToFloat64(s []int16) []float64 {
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = float64(v)
	}
	return out
}

func int32ToFloat64(s []int32) []float64 {
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = float64(v)
	}
	return out
}

func float64ToInt16(f []float64) []int16 {
	out := make([]int16, len(f))
	for i, v := range f {
		out[i] = int16(math.Round(v))
	}
	return out
}

func float64ToInt32(f []float64) []int32 {
	out := make([]int32, len(f))
	for i, v := range f {
		out[i] = int32(math.Round(v))
	}
	return out
}
