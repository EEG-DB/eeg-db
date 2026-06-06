package compress

import (
	"fmt"
	"math"
	"sort"
)

func encodeDCTLossyInt16(samples []int16, sampleRate float64, params LossyParams) ([]byte, error) {
	return encodeDCTLossy(samplesToFloat64(samples), sampleRate, params)
}

func encodeDCTLossyInt32(samples []int32, sampleRate float64, params LossyParams) ([]byte, error) {
	return encodeDCTLossy(int32ToFloat64(samples), sampleRate, params)
}

func decodeDCTLossyInt16(wire []byte, numSamples int) ([]int16, error) {
	f, err := decodeDCTLossy(wire, numSamples)
	if err != nil {
		return nil, err
	}
	return float64ToInt16(f), nil
}

func decodeDCTLossyInt32(wire []byte, numSamples int) ([]int32, error) {
	f, err := decodeDCTLossy(wire, numSamples)
	if err != nil {
		return nil, err
	}
	return float64ToInt32(f), nil
}

func encodeDCTLossy(samples []float64, sampleRate float64, params LossyParams) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("dct: empty samples")
	}
	keep := params.DCTKeepRatio
	if keep <= 0 {
		keep = DefaultLossyParams().DCTKeepRatio
	}
	segSize := SegmentSamplesForRate(sampleRate)
	segSize = nextPow2(segSize)
	if segSize < 16 {
		segSize = 16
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
		coeffs := dctII(padded)
		sparse := dctSelectCoeffs(coeffs, keep)
		segments = append(segments, sparse)
	}

	hdr := lossyWireHeader{
		NumSamples:  uint32(len(samples)),
		SampleRate:  rate,
		SegmentSize: uint32(segSize),
		Levels:      0,
		Method:      lossyMethodDCT,
		ParamPermil: floatToPermil(keep),
	}
	return encodeLossyWire(hdr, segments)
}

func decodeDCTLossy(wire []byte, numSamples int) ([]float64, error) {
	hdr, segments, err := decodeLossyWire(wire)
	if err != nil {
		return nil, err
	}
	if int(hdr.NumSamples) != numSamples {
		return nil, fmt.Errorf("dct: sample count mismatch %d vs %d", hdr.NumSamples, numSamples)
	}
	if hdr.Method != lossyMethodDCT {
		return nil, fmt.Errorf("dct: wrong method %d", hdr.Method)
	}
	keep := permilToFloat(hdr.ParamPermil)
	_ = keep
	segSize := int(hdr.SegmentSize)

	out := make([]float64, 0, numSamples)
	for _, sparse := range segments {
		n := nextPow2(segSize)
		coeffs := dctReconstructSparse(sparse, n)
		seg := dctIII(coeffs)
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

func dctII(x []float64) []float64 {
	n := len(x)
	out := make([]float64, n)
	scale := math.Sqrt(2.0 / float64(n))
	for k := 0; k < n; k++ {
		var sum float64
		for i := 0; i < n; i++ {
			sum += x[i] * math.Cos(math.Pi/float64(n)*(float64(i)+0.5)*float64(k))
		}
		out[k] = sum * scale
	}
	out[0] /= math.Sqrt2
	return out
}

func dctIII(X []float64) []float64 {
	n := len(X)
	out := make([]float64, n)
	scale := math.Sqrt(2.0 / float64(n))
	for i := 0; i < n; i++ {
		var sum float64
		for k := 0; k < n; k++ {
			coeff := X[k]
			if k == 0 {
				coeff /= math.Sqrt2
			}
			sum += coeff * math.Cos(math.Pi/float64(n)*(float64(i)+0.5)*float64(k))
		}
		out[i] = sum * scale
	}
	return out
}

type dctCoeff struct {
	idx int
	val float64
}

func dctSelectCoeffs(coeffs []float64, keepRatio float64) []int16 {
	n := len(coeffs)
	keep := int(math.Ceil(keepRatio * float64(n)))
	if keep < 1 {
		keep = 1
	}
	if keep > n {
		keep = n
	}
	list := make([]dctCoeff, n)
	for i, v := range coeffs {
		list[i] = dctCoeff{i, v}
	}
	sort.Slice(list, func(i, j int) bool {
		return math.Abs(list[i].val) > math.Abs(list[j].val)
	})
	maxAbs := 0.0
	for i := 0; i < keep; i++ {
		av := math.Abs(list[i].val)
		if av > maxAbs {
			maxAbs = av
		}
	}
	if maxAbs == 0 {
		maxAbs = 1
	}
	out := make([]int16, 3+keep*2)
	out[0] = int16(keep)
	bits := math.Float32bits(float32(maxAbs))
	out[1] = int16(bits)
	out[2] = int16(bits >> 16)
	for i := 0; i < keep; i++ {
		base := 3 + i*2
		out[base] = int16(list[i].idx)
		q := int(math.Round(list[i].val / maxAbs * 32767))
		if q > 32767 {
			q = 32767
		}
		if q < -32768 {
			q = -32768
		}
		out[base+1] = int16(q)
	}
	return out
}

func dctReconstructSparse(sparse []int16, n int) []float64 {
	coeffs := make([]float64, n)
	if len(sparse) < 3 {
		return coeffs
	}
	keep := int(sparse[0])
	scale := float64(math.Float32frombits(uint32(uint16(sparse[1])) | uint32(uint16(sparse[2]))<<16))
	if scale == 0 {
		scale = 1
	}
	for i := 0; i < keep; i++ {
		base := 3 + i*2
		if base+1 >= len(sparse) {
			break
		}
		idx := int(sparse[base])
		if idx < 0 || idx >= n {
			continue
		}
		coeffs[idx] = float64(sparse[base+1]) / 32767.0 * scale
	}
	return coeffs
}

func nextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}
