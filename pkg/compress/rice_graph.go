package compress

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
)

const (
	grrbMagic           = "GRRB"
	grrbVersion         = 1
	grrbEntrySize       = 16
	grrbHeaderFixedSize = 16
	grrbNoParent        = int16(-1)
)

type graphRiceEntry struct {
	ChannelID uint16
	Parent    int16
	Offset    uint32
	Size      uint32
}

// GraphRiceHeader describes a parsed adaptive graph-residual Rice bundle.
type GraphRiceHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	Parents       []int16
	SampleRate    uint32
	NumSamples    uint32
	Payloads      [][]byte
}

func grrbHeaderSize(numChannels int) int {
	return grrbHeaderFixedSize + numChannels*grrbEntrySize + 4 // + header CRC
}

// EncodeGraphRiceInt16 encodes aligned int16 EEG channels using adaptive
// parent-channel residuals and predictive Rice payloads.
func EncodeGraphRiceInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("grrb: channel data/id count mismatch")
	}
	int32Ch := make([][]int32, len(channels))
	for i, ch := range channels {
		int32Ch[i] = samplesToInt32(ch)
	}
	return encodeGraphRice(int32Ch, channelIDs, 16, sampleRate)
}

// EncodeGraphRiceInt24 encodes aligned int24 EEG channels.
func EncodeGraphRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeGraphRice(channels, channelIDs, 24, sampleRate)
}

func encodeGraphRice(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("grrb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > 65535 {
		return nil, fmt.Errorf("grrb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("grrb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("grrb: channel %d length %d != %d", i, len(ch), n)
		}
	}

	payloads := make([][]byte, nCh)
	parents := make([]int16, nCh)
	for ch := range parents {
		parents[ch] = grrbNoParent
	}

	var err error
	payloads[0], err = EncodePredictiveRiceInt32(channels[0])
	if err != nil {
		return nil, err
	}
	for ch := 1; ch < nCh; ch++ {
		bestPayload, err := EncodePredictiveRiceInt32(channels[ch])
		if err != nil {
			return nil, err
		}
		bestParent := grrbNoParent

		for parent := 0; parent < ch; parent++ {
			residual := make([]int32, n)
			for i := 0; i < n; i++ {
				residual[i] = channels[ch][i] - channels[parent][i]
			}
			payload, err := EncodePredictiveRiceInt32(residual)
			if err != nil {
				return nil, err
			}
			if len(payload) < len(bestPayload) {
				bestPayload = payload
				bestParent = int16(parent)
			}
		}
		payloads[ch] = bestPayload
		parents[ch] = bestParent
	}

	hdrSize := grrbHeaderSize(nCh)
	payloadStart := hdrSize
	total := hdrSize + 4 // bundle CRC
	for _, p := range payloads {
		total += len(p)
	}
	out := make([]byte, total)
	copy(out[0:4], grrbMagic)
	out[4] = grrbVersion
	out[5] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))

	pos := payloadStart
	for i, id := range channelIDs {
		entryOff := grrbHeaderFixedSize + i*grrbEntrySize
		binary.LittleEndian.PutUint16(out[entryOff:entryOff+2], id)
		binary.LittleEndian.PutUint16(out[entryOff+2:entryOff+4], uint16(parents[i]))
		binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(pos))
		binary.LittleEndian.PutUint32(out[entryOff+8:entryOff+12], uint32(len(payloads[i])))
		copy(out[pos:], payloads[i])
		pos += len(payloads[i])
	}
	hdrCRCOff := grrbHeaderFixedSize + nCh*grrbEntrySize
	binary.LittleEndian.PutUint32(out[hdrCRCOff:hdrCRCOff+4], crc32.ChecksumIEEE(out[:hdrCRCOff]))
	binary.LittleEndian.PutUint32(out[pos:pos+4], crc32.ChecksumIEEE(out[:pos]))
	return out, nil
}

// ParseGraphRice parses and validates a graph-residual Rice bundle.
func ParseGraphRice(data []byte) (GraphRiceHeader, error) {
	if len(data) < grrbHeaderFixedSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: too short")
	}
	if string(data[:4]) != grrbMagic {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bad magic")
	}
	if data[4] != grrbVersion {
		return GraphRiceHeader{}, fmt.Errorf("grrb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: invalid channel count %d", nCh)
	}
	hdrCRCOff := grrbHeaderFixedSize + nCh*grrbEntrySize
	hdrSize := hdrCRCOff + 4
	if len(data) < hdrSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: truncated header")
	}
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff:hdrSize])
	if crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: header CRC mismatch")
	}

	ids := make([]uint16, nCh)
	parents := make([]int16, nCh)
	payloads := make([][]byte, nCh)
	for i := 0; i < nCh; i++ {
		entryOff := grrbHeaderFixedSize + i*grrbEntrySize
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		parents[i] = int16(binary.LittleEndian.Uint16(data[entryOff+2 : entryOff+4]))
		payloadOff := int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
		payloadSize := int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
		if parents[i] != grrbNoParent && (parents[i] < 0 || int(parents[i]) >= i) {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid parent %d for channel %d", parents[i], i)
		}
		if payloadOff < hdrSize || payloadSize <= 0 || payloadOff+payloadSize > len(data)-4 {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
	}
	wantBundleCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if crc32.ChecksumIEEE(data[:len(data)-4]) != wantBundleCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bundle CRC mismatch")
	}
	return GraphRiceHeader{
		BitsPerSample: bits,
		ChannelIDs:    ids,
		Parents:       parents,
		SampleRate:    binary.LittleEndian.Uint32(data[8:12]),
		NumSamples:    binary.LittleEndian.Uint32(data[12:16]),
		Payloads:      payloads,
	}, nil
}

func DecodeGraphRiceInt16Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int16, error) {
	raw, err := decodeGraphRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

func DecodeGraphRiceInt24Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	return decodeGraphRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
}

func decodeGraphRiceChannel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	hdr, err := ParseGraphRice(bundle)
	if err != nil {
		return nil, err
	}
	n := int(hdr.NumSamples)
	if channelIndex < 0 || channelIndex >= len(hdr.Payloads) {
		return nil, fmt.Errorf("grrb: channel index %d out of range", channelIndex)
	}
	if sampleStart < 0 {
		sampleStart = 0
	}
	if sampleEnd <= 0 || sampleEnd > n {
		sampleEnd = n
	}
	if sampleStart > sampleEnd {
		return nil, fmt.Errorf("grrb: invalid range [%d:%d)", sampleStart, sampleEnd)
	}

	memo := make(map[int][]int32)
	var decode func(int) ([]int32, error)
	decode = func(idx int) ([]int32, error) {
		if values, ok := memo[idx]; ok {
			return values, nil
		}
		values, err := DecodePredictiveRiceInt32Range(hdr.Payloads[idx], n, sampleStart, sampleEnd)
		if err != nil {
			return nil, err
		}
		parent := hdr.Parents[idx]
		if parent != grrbNoParent {
			parentValues, err := decode(int(parent))
			if err != nil {
				return nil, err
			}
			for i := range values {
				values[i] += parentValues[i]
			}
		}
		memo[idx] = values
		return values, nil
	}
	return decode(channelIndex)
}
