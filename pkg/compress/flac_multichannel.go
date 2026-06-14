package compress

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

const (
	mcfbMagic           = "MCFB"
	mcfbVersion         = 1
	mcfbHeaderFixedSize = 16
	BundleChannelDescSize = 8

	maxMultiChannelFLAC = 8
)

// BundleChannelDesc is stored in a 0x14 chunk payload (8 bytes).
type BundleChannelDesc struct {
	ChannelIndex    uint16
	Reserved        uint16
	BundleDataOffset uint32
}

func SerializeBundleChannelDesc(d BundleChannelDesc) []byte {
	buf := make([]byte, BundleChannelDescSize)
	binary.LittleEndian.PutUint16(buf[0:2], d.ChannelIndex)
	binary.LittleEndian.PutUint16(buf[2:4], d.Reserved)
	binary.LittleEndian.PutUint32(buf[4:8], d.BundleDataOffset)
	return buf
}

func ParseBundleChannelDesc(data []byte) (BundleChannelDesc, error) {
	if len(data) < BundleChannelDescSize {
		return BundleChannelDesc{}, fmt.Errorf("bundle channel desc too short: %d", len(data))
	}
	return BundleChannelDesc{
		ChannelIndex:     binary.LittleEndian.Uint16(data[0:2]),
		Reserved:         binary.LittleEndian.Uint16(data[2:4]),
		BundleDataOffset: binary.LittleEndian.Uint32(data[4:8]),
	}, nil
}

// MCFBHeader describes a parsed multi-channel FLAC bundle.
type MCFBHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	SampleRate    uint32
	NumSamples    uint32
	FLACData      []byte
}

func mcfbHeaderSize(numChannels int) int {
	return 24 + 2*numChannels // fixed 16 + channel IDs + FLACSize + HeaderCRC32
}

func mcfbTotalSize(numChannels int, flacSize int) int {
	return mcfbHeaderSize(numChannels) + flacSize + 4 // + bundle CRC
}

// EncodeMCFBInt16 encodes aligned multi-channel int16 PCM into an MCFB blob.
func EncodeMCFBInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("mcfb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > maxMultiChannelFLAC {
		return nil, fmt.Errorf("mcfb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("mcfb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("mcfb: channel %d length %d != %d", i, len(ch), n)
		}
	}
	int32Ch := make([][]int32, nCh)
	for i, ch := range channels {
		int32Ch[i] = samplesToInt32(ch)
	}
	return encodeMCFB(int32Ch, channelIDs, 16, sampleRate, n)
}

// EncodeMCFBInt24 encodes aligned multi-channel int24 PCM into an MCFB blob.
func EncodeMCFBInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("mcfb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > maxMultiChannelFLAC {
		return nil, fmt.Errorf("mcfb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("mcfb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("mcfb: channel %d length %d != %d", i, len(ch), n)
		}
	}
	return encodeMCFB(channels, channelIDs, 24, sampleRate, n)
}

func encodeMCFB(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, numSamples int) ([]byte, error) {
	flacBytes, err := encodeMultiChannelFLAC(channels, bits, sampleRate, numSamples)
	if err != nil {
		return nil, err
	}
	nCh := len(channels)
	total := mcfbTotalSize(nCh, len(flacBytes))
	out := make([]byte, total)

	copy(out[0:4], mcfbMagic)
	out[4] = mcfbVersion
	out[5] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(numSamples))
	for i, id := range channelIDs {
		binary.LittleEndian.PutUint16(out[16+i*2:18+i*2], id)
	}
	off := 16 + 2*nCh
	binary.LittleEndian.PutUint32(out[off:off+4], uint32(len(flacBytes)))
	off += 4
	binary.LittleEndian.PutUint32(out[off:off+4], crc32.ChecksumIEEE(out[0:off]))
	off += 4
	copy(out[off:], flacBytes)
	off += len(flacBytes)
	binary.LittleEndian.PutUint32(out[off:off+4], crc32.ChecksumIEEE(out[0:off]))
	return out, nil
}

func encodeMultiChannelFLAC(channels [][]int32, bits uint8, sampleRate float64, numSamples int) ([]byte, error) {
	nCh := len(channels)
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	blockSize := uint16(SegmentSamplesForRate(sampleRate))
	if blockSize < 16 {
		blockSize = 16
	}

	info := &meta.StreamInfo{
		BlockSizeMin:  blockSize,
		BlockSizeMax:  blockSize,
		SampleRate:    rate,
		NChannels:     uint8(nCh),
		BitsPerSample: bits,
		NSamples:      uint64(numSamples),
	}

	var stream bytes.Buffer
	enc, err := flac.NewEncoder(&stream, info)
	if err != nil {
		return nil, fmt.Errorf("flac encoder: %w", err)
	}
	enc.EnablePredictionAnalysis(true)

	chLayout := flacChannelsForCount(nCh)
	for offset := 0; offset < numSamples; {
		end := offset + int(blockSize)
		if end > numSamples {
			end = numSamples
		}
		frameLen := end - offset
		subframes := make([]*frame.Subframe, nCh)
		for ch := 0; ch < nCh; ch++ {
			subframes[ch] = &frame.Subframe{
				SubHeader: frame.SubHeader{Pred: frame.PredVerbatim},
				Samples:   append([]int32(nil), channels[ch][offset:end]...),
				NSamples:  frameLen,
			}
		}
		f := &frame.Frame{
			Header: frame.Header{
				HasFixedBlockSize: true,
				BlockSize:         uint16(frameLen),
				SampleRate:        rate,
				Channels:          chLayout,
				BitsPerSample:     bits,
			},
			Subframes: subframes,
		}
		if err := enc.WriteFrame(f); err != nil {
			return nil, fmt.Errorf("flac write frame: %w", err)
		}
		offset = end
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("flac close: %w", err)
	}
	return stream.Bytes(), nil
}

func flacChannelsForCount(n int) frame.Channels {
	switch n {
	case 1:
		return frame.ChannelsMono
	case 2:
		return frame.ChannelsLR
	case 3:
		return frame.ChannelsLRC
	case 4:
		return frame.ChannelsLRLsRs
	case 5:
		return frame.ChannelsLRCLsRs
	case 6:
		return frame.ChannelsLRCLfeLsRs
	case 7:
		return frame.ChannelsLRCLfeCsSlSr
	case 8:
		return frame.ChannelsLRCLfeLsRsSlSr
	default:
		return frame.ChannelsMono
	}
}

// ParseMCFB parses and validates an MCFB blob.
func ParseMCFB(data []byte) (MCFBHeader, error) {
	if len(data) < mcfbHeaderFixedSize+8 {
		return MCFBHeader{}, fmt.Errorf("mcfb: too short")
	}
	if string(data[0:4]) != mcfbMagic {
		return MCFBHeader{}, fmt.Errorf("mcfb: bad magic")
	}
	if data[4] != mcfbVersion {
		return MCFBHeader{}, fmt.Errorf("mcfb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 || nCh > maxMultiChannelFLAC {
		return MCFBHeader{}, fmt.Errorf("mcfb: invalid channel count %d", nCh)
	}
	hdrLen := mcfbHeaderSize(nCh)
	if len(data) < hdrLen+4 {
		return MCFBHeader{}, fmt.Errorf("mcfb: truncated header")
	}
	flacSizeOff := 16 + 2*nCh
	flacSize := int(binary.LittleEndian.Uint32(data[flacSizeOff : flacSizeOff+4]))
	hdrCRCOff := flacSizeOff + 4
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff : hdrCRCOff+4])
	if crc32.ChecksumIEEE(data[0:hdrCRCOff]) != wantHdrCRC {
		return MCFBHeader{}, fmt.Errorf("mcfb: header CRC mismatch")
	}
	rate := binary.LittleEndian.Uint32(data[8:12])
	numSamples := binary.LittleEndian.Uint32(data[12:16])
	ids := make([]uint16, nCh)
	for i := 0; i < nCh; i++ {
		ids[i] = binary.LittleEndian.Uint16(data[16+i*2 : 18+i*2])
	}
	total := hdrLen + flacSize + 4
	if len(data) < total {
		return MCFBHeader{}, fmt.Errorf("mcfb: truncated payload")
	}
	flacData := data[hdrLen : hdrLen+flacSize]
	wantBundleCRC := binary.LittleEndian.Uint32(data[total-4 : total])
	if crc32.ChecksumIEEE(data[0:total-4]) != wantBundleCRC {
		return MCFBHeader{}, fmt.Errorf("mcfb: bundle CRC mismatch")
	}
	return MCFBHeader{
		BitsPerSample: bits,
		ChannelIDs:    ids,
		SampleRate:    rate,
		NumSamples:    numSamples,
		FLACData:      flacData,
	}, nil
}

// DecodeMCFBInt16Channel decodes one channel from an MCFB blob.
func DecodeMCFBInt16Channel(mcfb []byte, channelIndex int, sampleStart, sampleEnd int) ([]int16, error) {
	raw, err := decodeMCFBChannel(mcfb, channelIndex, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

// DecodeMCFBInt24Channel decodes one channel from an MCFB blob.
func DecodeMCFBInt24Channel(mcfb []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	return decodeMCFBChannel(mcfb, channelIndex, sampleStart, sampleEnd)
}

func decodeMCFBChannel(mcfb []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	hdr, err := ParseMCFB(mcfb)
	if err != nil {
		return nil, err
	}
	n := int(hdr.NumSamples)
	if channelIndex < 0 || channelIndex >= len(hdr.ChannelIDs) {
		return nil, fmt.Errorf("mcfb: channel index %d out of range", channelIndex)
	}
	if sampleStart < 0 {
		sampleStart = 0
	}
	if sampleEnd <= 0 || sampleEnd > n {
		sampleEnd = n
	}
	if sampleStart > sampleEnd {
		return nil, fmt.Errorf("mcfb: invalid range [%d:%d)", sampleStart, sampleEnd)
	}

	stream, err := flac.New(bytes.NewReader(hdr.FLACData))
	if err != nil {
		return nil, fmt.Errorf("mcfb flac open: %w", err)
	}

	if sampleStart == 0 && sampleEnd == n {
		return decodeMCFBChannelFull(stream, channelIndex, n)
	}

	out := make([]int32, 0, sampleEnd-sampleStart)
	pos := 0
	for pos < sampleEnd {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("mcfb flac parse: %w", err)
		}
		if channelIndex >= len(f.Subframes) {
			return nil, fmt.Errorf("mcfb: frame has %d subframes, want index %d", len(f.Subframes), channelIndex)
		}
		samples := f.Subframes[channelIndex].Samples
		frameLen := len(samples)
		frameEnd := pos + frameLen
		if frameEnd <= sampleStart {
			pos = frameEnd
			continue
		}
		if pos >= sampleEnd {
			break
		}
		localStart := 0
		localEnd := frameLen
		if pos < sampleStart {
			localStart = sampleStart - pos
		}
		if frameEnd > sampleEnd {
			localEnd = frameLen - (frameEnd - sampleEnd)
		}
		out = append(out, samples[localStart:localEnd]...)
		pos = frameEnd
	}
	if len(out) != sampleEnd-sampleStart {
		return nil, fmt.Errorf("mcfb range decode got %d samples, want %d", len(out), sampleEnd-sampleStart)
	}
	return out, nil
}

func decodeMCFBChannelFull(stream *flac.Stream, channelIndex, n int) ([]int32, error) {
	all := make([]int32, 0, n)
	for {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("mcfb flac parse: %w", err)
		}
		if channelIndex >= len(f.Subframes) {
			return nil, fmt.Errorf("mcfb: frame has %d subframes, want index %d", len(f.Subframes), channelIndex)
		}
		all = append(all, f.Subframes[channelIndex].Samples...)
	}
	if len(all) != n {
		return nil, fmt.Errorf("mcfb: decoded %d samples, want %d", len(all), n)
	}
	return all, nil
}
