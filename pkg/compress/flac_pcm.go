package compress

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

const (
	pcmHeaderNumSamples = 0
	pcmHeaderSampleRate = 4
	pcmHeaderSize       = 8
)

func encodeFLACInt16(samples []int16, sampleRate float64) ([]byte, error) {
	return encodeFLAC(samplesToInt32(samples), 16, sampleRate, len(samples))
}

func encodeFLACInt24(samples []int32, sampleRate float64) ([]byte, error) {
	return encodeFLAC(samples, 24, sampleRate, len(samples))
}

func encodeFLAC(samples []int32, bits uint8, sampleRate float64, numSamples int) ([]byte, error) {
	if numSamples == 0 {
		return nil, fmt.Errorf("flac: empty samples")
	}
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
		NChannels:     1,
		BitsPerSample: bits,
		NSamples:      uint64(numSamples),
	}

	var stream bytes.Buffer
	enc, err := flac.NewEncoder(&stream, info)
	if err != nil {
		return nil, fmt.Errorf("flac encoder: %w", err)
	}
	enc.EnablePredictionAnalysis(true)

	for offset := 0; offset < numSamples; {
		end := offset + int(blockSize)
		if end > numSamples {
			end = numSamples
		}
		chunk := samples[offset:end]
		f := &frame.Frame{
			Header: frame.Header{
				HasFixedBlockSize: true,
				BlockSize:         uint16(len(chunk)),
				SampleRate:        rate,
				Channels:          frame.ChannelsMono,
				BitsPerSample:     bits,
			},
			Subframes: []*frame.Subframe{{
				SubHeader: frame.SubHeader{Pred: frame.PredVerbatim},
				Samples:   append([]int32(nil), chunk...),
				NSamples:  len(chunk),
			}},
		}
		if err := enc.WriteFrame(f); err != nil {
			return nil, fmt.Errorf("flac write frame: %w", err)
		}
		offset = end
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("flac close: %w", err)
	}

	out := make([]byte, pcmHeaderSize+stream.Len())
	binary.LittleEndian.PutUint32(out[pcmHeaderNumSamples:], uint32(numSamples))
	binary.LittleEndian.PutUint32(out[pcmHeaderSampleRate:], rate)
	copy(out[pcmHeaderSize:], stream.Bytes())
	return out, nil
}

func decodeFLACInt16Range(wire []byte, numSamples, start, end int) ([]int16, error) {
	raw, err := decodeFLACRange(wire, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

func decodeFLACInt24Range(wire []byte, numSamples, start, end int) ([]int32, error) {
	return decodeFLACRange(wire, numSamples, start, end)
}

func decodeFLACRange(wire []byte, numSamples, start, end int) ([]int32, error) {
	if len(wire) < pcmHeaderSize {
		return nil, fmt.Errorf("flac payload too short: %d bytes", len(wire))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("flac: invalid sample count %d", numSamples)
	}
	hdrSamples := int(binary.LittleEndian.Uint32(wire[pcmHeaderNumSamples:]))
	if hdrSamples != numSamples {
		return nil, fmt.Errorf("flac header sample mismatch: %d vs %d", hdrSamples, numSamples)
	}
	if start < 0 {
		start = 0
	}
	if end <= 0 || end > numSamples {
		end = numSamples
	}
	if start >= end {
		return []int32{}, nil
	}
	if start == 0 && end == numSamples {
		return decodeFLACRangeFull(wire, numSamples)
	}

	stream, err := flac.New(bytes.NewReader(wire[pcmHeaderSize:]))
	if err != nil {
		return nil, fmt.Errorf("flac open: %w", err)
	}

	out := make([]int32, 0, end-start)
	pos := 0
	for pos < end {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("flac parse frame: %w", err)
		}
		if len(f.Subframes) != 1 {
			return nil, fmt.Errorf("flac: expected mono, got %d subframes", len(f.Subframes))
		}
		samples := f.Subframes[0].Samples
		frameLen := len(samples)
		frameEnd := pos + frameLen
		if frameEnd <= start {
			pos = frameEnd
			continue
		}
		if pos >= end {
			break
		}
		localStart := 0
		localEnd := frameLen
		if pos < start {
			localStart = start - pos
		}
		if frameEnd > end {
			localEnd = frameLen - (frameEnd - end)
		}
		out = append(out, samples[localStart:localEnd]...)
		pos = frameEnd
	}
	if len(out) != end-start {
		return nil, fmt.Errorf("flac range decode got %d samples, want %d", len(out), end-start)
	}
	return out, nil
}

func decodeFLACRangeFull(wire []byte, numSamples int) ([]int32, error) {
	stream, err := flac.New(bytes.NewReader(wire[pcmHeaderSize:]))
	if err != nil {
		return nil, fmt.Errorf("flac open: %w", err)
	}
	all := make([]int32, 0, numSamples)
	for {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("flac parse frame: %w", err)
		}
		if len(f.Subframes) != 1 {
			return nil, fmt.Errorf("flac: expected mono, got %d subframes", len(f.Subframes))
		}
		all = append(all, f.Subframes[0].Samples...)
	}
	if len(all) != numSamples {
		return nil, fmt.Errorf("flac decoded %d samples, want %d", len(all), numSamples)
	}
	return all, nil
}

func samplesToInt32(in []int16) []int32 {
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}
