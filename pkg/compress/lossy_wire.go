package compress

import (
	"encoding/binary"
	"fmt"
)

const (
	lossyWireHeaderSize = 16
	lossyMethodDWT      = 1
	lossyMethodDCT      = 2
)

type lossyWireHeader struct {
	NumSamples  uint32
	SampleRate  uint32
	SegmentSize uint32
	Levels      uint8
	Method      uint8
	ParamPermil uint16 // threshold or keep ratio × 1000
}

func encodeLossyWire(hdr lossyWireHeader, segments [][]int16) ([]byte, error) {
	initZstd()
	var segBuf []byte
	segBuf = binary.AppendUvarint(segBuf, uint64(len(segments)))
	for _, seg := range segments {
		raw := int16SliceToBytes(seg)
		comp := zstdEnc.EncodeAll(raw, nil)
		segBuf = binary.AppendUvarint(segBuf, uint64(len(comp)))
		segBuf = append(segBuf, comp...)
	}
	out := make([]byte, lossyWireHeaderSize+len(segBuf))
	binary.LittleEndian.PutUint32(out[0:4], hdr.NumSamples)
	binary.LittleEndian.PutUint32(out[4:8], hdr.SampleRate)
	binary.LittleEndian.PutUint32(out[8:12], hdr.SegmentSize)
	out[12] = hdr.Levels
	out[13] = hdr.Method
	binary.LittleEndian.PutUint16(out[14:16], hdr.ParamPermil)
	copy(out[lossyWireHeaderSize:], segBuf)
	return out, nil
}

func decodeLossyWire(wire []byte) (lossyWireHeader, [][]int16, error) {
	if len(wire) < lossyWireHeaderSize {
		return lossyWireHeader{}, nil, fmt.Errorf("lossy payload too short")
	}
	hdr := lossyWireHeader{
		NumSamples:  binary.LittleEndian.Uint32(wire[0:4]),
		SampleRate:  binary.LittleEndian.Uint32(wire[4:8]),
		SegmentSize: binary.LittleEndian.Uint32(wire[8:12]),
		Levels:      wire[12],
		Method:      wire[13],
		ParamPermil: binary.LittleEndian.Uint16(wire[14:16]),
	}
	pos := lossyWireHeaderSize
	nSeg, n := binary.Uvarint(wire[pos:])
	if n <= 0 {
		return hdr, nil, fmt.Errorf("lossy: bad segment count")
	}
	pos += n
	segments := make([][]int16, nSeg)
	for i := uint64(0); i < nSeg; i++ {
		compLen, m := binary.Uvarint(wire[pos:])
		if m <= 0 {
			return hdr, nil, fmt.Errorf("lossy: bad segment %d length", i)
		}
		pos += m
		if pos+int(compLen) > len(wire) {
			return hdr, nil, fmt.Errorf("lossy: segment %d truncated", i)
		}
		raw, err := zstdDec.DecodeAll(wire[pos:pos+int(compLen)], nil)
		if err != nil {
			return hdr, nil, fmt.Errorf("lossy zstd: %w", err)
		}
		segments[i] = bytesToInt16Slice(raw)
		pos += int(compLen)
	}
	return hdr, segments, nil
}

func int16SliceToBytes(s []int16) []byte {
	b := make([]byte, len(s)*2)
	for i, v := range s {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return b
}

func bytesToInt16Slice(b []byte) []int16 {
	if len(b)%2 != 0 {
		return nil
	}
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[i*2:]))
	}
	return out
}

func floatToPermil(x float64) uint16 {
	if x < 0 {
		x = 0
	}
	if x > 1 {
		x = 1
	}
	return uint16(x * 1000)
}

func permilToFloat(p uint16) float64 {
	return float64(p) / 1000.0
}
