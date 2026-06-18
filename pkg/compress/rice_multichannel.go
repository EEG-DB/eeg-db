package compress

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
)

const (
	mcrbMagic           = "MCRB"
	mcrbVersion         = 1
	mcrbEntrySize       = 12
	mcrbHeaderFixedSize = 16
)

type mcrbEntry struct {
	ChannelID uint16
	Offset    uint32
	Size      uint32
}

// MCRiceHeader describes a parsed multi-channel predictive Rice bundle.
type MCRiceHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	SampleRate    uint32
	NumSamples    uint32
	Payloads      [][]byte
}

func mcrbHeaderSize(numChannels int) int {
	return mcrbHeaderFixedSize + numChannels*mcrbEntrySize + 4 // + header CRC
}

// EncodeMCRiceInt16 encodes aligned multi-channel int16 data. Channel 0 is stored
// directly; later channels store reversible residuals from channel 0.
func EncodeMCRiceInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("mcrb: channel data/id count mismatch")
	}
	int32Ch := make([][]int32, len(channels))
	for i, ch := range channels {
		int32Ch[i] = samplesToInt32(ch)
	}
	return encodeMCRice(int32Ch, channelIDs, 16, sampleRate)
}

// EncodeMCRiceInt24 encodes aligned multi-channel int24 data.
func EncodeMCRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeMCRice(channels, channelIDs, 24, sampleRate)
}

func encodeMCRice(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("mcrb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > 65535 {
		return nil, fmt.Errorf("mcrb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("mcrb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("mcrb: channel %d length %d != %d", i, len(ch), n)
		}
	}

	payloads := make([][]byte, nCh)
	ref := channels[0]
	var err error
	payloads[0], err = EncodePredictiveRiceInt32(ref)
	if err != nil {
		return nil, err
	}
	for ch := 1; ch < nCh; ch++ {
		residual := make([]int32, n)
		for i := 0; i < n; i++ {
			residual[i] = channels[ch][i] - ref[i]
		}
		payloads[ch], err = EncodePredictiveRiceInt32(residual)
		if err != nil {
			return nil, err
		}
	}

	hdrSize := mcrbHeaderSize(nCh)
	payloadStart := hdrSize
	total := hdrSize + 4 // bundle CRC
	for _, p := range payloads {
		total += len(p)
	}
	out := make([]byte, total)
	copy(out[0:4], mcrbMagic)
	out[4] = mcrbVersion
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
		entryOff := mcrbHeaderFixedSize + i*mcrbEntrySize
		binary.LittleEndian.PutUint16(out[entryOff:entryOff+2], id)
		binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(pos))
		binary.LittleEndian.PutUint32(out[entryOff+8:entryOff+12], uint32(len(payloads[i])))
		copy(out[pos:], payloads[i])
		pos += len(payloads[i])
	}
	hdrCRCOff := mcrbHeaderFixedSize + nCh*mcrbEntrySize
	binary.LittleEndian.PutUint32(out[hdrCRCOff:hdrCRCOff+4], crc32.ChecksumIEEE(out[:hdrCRCOff]))
	binary.LittleEndian.PutUint32(out[pos:pos+4], crc32.ChecksumIEEE(out[:pos]))
	return out, nil
}

// ParseMCRice parses and validates a multi-channel Rice bundle.
func ParseMCRice(data []byte) (MCRiceHeader, error) {
	if len(data) < mcrbHeaderFixedSize+4 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: too short")
	}
	if string(data[:4]) != mcrbMagic {
		return MCRiceHeader{}, fmt.Errorf("mcrb: bad magic")
	}
	if data[4] != mcrbVersion {
		return MCRiceHeader{}, fmt.Errorf("mcrb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: invalid channel count %d", nCh)
	}
	hdrCRCOff := mcrbHeaderFixedSize + nCh*mcrbEntrySize
	hdrSize := hdrCRCOff + 4
	if len(data) < hdrSize+4 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: truncated header")
	}
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff:hdrSize])
	if crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return MCRiceHeader{}, fmt.Errorf("mcrb: header CRC mismatch")
	}

	ids := make([]uint16, nCh)
	payloads := make([][]byte, nCh)
	for i := 0; i < nCh; i++ {
		entryOff := mcrbHeaderFixedSize + i*mcrbEntrySize
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		payloadOff := int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
		payloadSize := int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
		if payloadOff < hdrSize || payloadSize <= 0 || payloadOff+payloadSize > len(data)-4 {
			return MCRiceHeader{}, fmt.Errorf("mcrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
	}
	wantBundleCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if crc32.ChecksumIEEE(data[:len(data)-4]) != wantBundleCRC {
		return MCRiceHeader{}, fmt.Errorf("mcrb: bundle CRC mismatch")
	}
	return MCRiceHeader{
		BitsPerSample: bits,
		ChannelIDs:    ids,
		SampleRate:    binary.LittleEndian.Uint32(data[8:12]),
		NumSamples:    binary.LittleEndian.Uint32(data[12:16]),
		Payloads:      payloads,
	}, nil
}

func DecodeMCRiceInt16Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int16, error) {
	raw, err := decodeMCRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

func DecodeMCRiceInt24Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	return decodeMCRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
}

func decodeMCRiceChannel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	hdr, err := ParseMCRice(bundle)
	if err != nil {
		return nil, err
	}
	n := int(hdr.NumSamples)
	if channelIndex < 0 || channelIndex >= len(hdr.Payloads) {
		return nil, fmt.Errorf("mcrb: channel index %d out of range", channelIndex)
	}
	if sampleStart < 0 {
		sampleStart = 0
	}
	if sampleEnd <= 0 || sampleEnd > n {
		sampleEnd = n
	}
	if sampleStart > sampleEnd {
		return nil, fmt.Errorf("mcrb: invalid range [%d:%d)", sampleStart, sampleEnd)
	}
	ref, err := DecodePredictiveRiceInt32Range(hdr.Payloads[0], n, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	if channelIndex == 0 {
		return ref, nil
	}
	residual, err := DecodePredictiveRiceInt32Range(hdr.Payloads[channelIndex], n, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	for i := range ref {
		ref[i] += residual[i]
	}
	return ref, nil
}
