package compress

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func synthEEGLike(n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		t := float64(i) / 250.0
		v := 800*math.Sin(2*math.Pi*10*t) + 400*math.Sin(2*math.Pi*20*t)
		v += 200 * math.Sin(2*math.Pi*50*t)
		if i%37 == 0 {
			v += 3000
		}
		out[i] = int16(v)
	}
	return out
}

func snrDB(orig, recon []int16) float64 {
	if len(orig) != len(recon) || len(orig) == 0 {
		return 0
	}
	var sig, err float64
	for i := range orig {
		d := float64(orig[i] - recon[i])
		err += d * d
		sig += float64(orig[i]) * float64(orig[i])
	}
	if err == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(sig/err)
}

func TestHaarForwardInverseIdentity(t *testing.T) {
	data := make([]float64, 256)
	for i := range data {
		data[i] = float64(i%50) * 10
	}
	flat, approxLen := dwtHaarForward(data, 3)
	recon := dwtHaarInverse(flat, approxLen, 3)
	require.Len(t, recon, len(data))
	var maxDiff float64
	for i := range data {
		d := math.Abs(data[i] - recon[i])
		if d > maxDiff {
			maxDiff = d
		}
	}
	assert.Less(t, maxDiff, 1e-9, "haar roundtrip should be lossless before quantize")
}

func TestDWTQuantizeRoundTrip(t *testing.T) {
	data := make([]float64, 256)
	for i := range data {
		data[i] = float64(i%50) * 10
	}
	flat, approxLen := dwtHaarForward(data, 3)
	dwtThresholdFlat(flat, approxLen, 3, 0.05)
	scale := coeffsMaxAbs(flat)
	seg := packSegmentWithScale(flat, scale)
	sc, coeffs, err := unpackSegmentScale(seg)
	require.NoError(t, err)
	flat2 := dequantizeCoeffsWithScale(coeffs, sc)
	recon := dwtHaarInverse(flat2, approxLen, 3)
	var maxDiff float64
	for i := range data {
		d := math.Abs(data[i] - recon[i])
		if d > maxDiff {
			maxDiff = d
		}
	}
	assert.Greater(t, maxDiff, 0.0)
	assert.Less(t, maxDiff, 50.0)
}

func TestLossyWireRoundTrip(t *testing.T) {
	segments := [][]int16{{1, 2, 3, 4, 5, 6}}
	hdr := lossyWireHeader{NumSamples: 4, SampleRate: 250, SegmentSize: 256, Levels: 3, Method: lossyMethodDWT, ParamPermil: 50}
	wire, err := encodeLossyWire(hdr, segments)
	require.NoError(t, err)
	hdr2, segs2, err := decodeLossyWire(wire)
	require.NoError(t, err)
	assert.Equal(t, hdr.NumSamples, hdr2.NumSamples)
	require.Len(t, segs2, 1)
	assert.Equal(t, segments[0], segs2[0])
}

func TestDWTSegmentWirePreservesCoeffs(t *testing.T) {
	data := make([]float64, 256)
	for i := range data {
		data[i] = float64(i % 50)
	}
	flat, approxLen := dwtHaarForward(data, 3)
	dwtThresholdFlat(flat, approxLen, 3, 0.05)
	scale := coeffsMaxAbs(flat)
	seg := packSegmentWithScale(flat, scale)
	sc0, _, err := unpackSegmentScale(seg)
	require.NoError(t, err)
	assert.InDelta(t, scale, sc0, scale*1e-5)
	hdr := lossyWireHeader{NumSamples: 256, SampleRate: 250, SegmentSize: 256, Levels: 3, Method: lossyMethodDWT}
	wire, err := encodeLossyWire(hdr, [][]int16{seg})
	require.NoError(t, err)
	_, segs, err := decodeLossyWire(wire)
	require.NoError(t, err)
	require.Len(t, segs, 1)
	assert.Equal(t, seg, segs[0])
	sc, coeffs, err := unpackSegmentScale(segs[0])
	require.NoError(t, err)
	assert.InDelta(t, scale, sc, scale*1e-5)
	assert.Equal(t, seg[2:], coeffs)
}

func TestDWTFloatWireRoundTrip(t *testing.T) {
	data := make([]float64, 256)
	for i := range data {
		data[i] = float64(800 * math.Sin(2*math.Pi*10*float64(i)/250.0))
	}
	wire, err := encodeDWTLossy(data, 250, DefaultLossyParams())
	require.NoError(t, err)
	got, err := decodeDWTLossy(wire, len(data))
	require.NoError(t, err)
	var nz int
	for _, v := range got {
		if math.Abs(v) > 1 {
			nz++
		}
	}
	assert.Greater(t, nz, 0)
}

func TestDWTLossyRoundTrip(t *testing.T) {
	samples := synthEEGLike(2500)
	payload, algo, err := EncodeLossyInt16(samples, LossyCodecDWT, 250, DefaultLossyParams())
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressDWTLossy), algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeLossyInt16Range(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, len(samples), len(got))
	assert.Greater(t, snrDB(samples, got), 15.0)
}

func TestDCTLossyRoundTrip(t *testing.T) {
	samples := synthEEGLike(2500)
	payload, algo, err := EncodeLossyInt16(samples, LossyCodecDCT, 250, DefaultLossyParams())
	require.NoError(t, err)
	assert.Equal(t, uint8(commonCompressDCTLossy), algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeLossyInt16Range(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, len(samples), len(got))
	assert.Greater(t, snrDB(samples, got), 8.0)
}
