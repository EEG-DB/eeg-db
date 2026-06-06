package compress

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"

	"github.com/eegdb/eegdb/pkg/compress/wavpacknative"
	"github.com/eegdb/eegdb/pkg/compress/wvencode"
)

const (
	wvpHeaderNumSamples    = 0
	wvpHeaderSampleRate    = 4
	wvpHeaderBitsPerSample = 8
	wvpHeaderStreamVersion = 12
	wvpHeaderSize          = 16
)

const wvStreamVersion = 0x405 // wvencode.CUR_STREAM_VERS

func encodeWavPackInt16(samples []int16, sampleRate float64) ([]byte, error) {
	return encodeWavPackPCM(samplesToInt32(samples), 16, sampleRate)
}

func encodeWavPackInt24(samples []int32, sampleRate float64) ([]byte, error) {
	return encodeWavPackPCM(samples, 24, sampleRate)
}

func encodeWavPackPCM(samples []int32, bits int, sampleRate float64) ([]byte, error) {
	n := len(samples)
	if n == 0 {
		return nil, fmt.Errorf("wavpack: empty samples")
	}
	rate := uint(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	bytesPerSample := (bits + 7) / 8

	tmp, err := os.CreateTemp("", "eegdb-wv-*.wv")
	if err != nil {
		return nil, fmt.Errorf("wavpack temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	wpc := &wvencode.WavpackContext{Outfile: tmp}
	cfg := &wvencode.WavpackConfig{
		Bits_per_sample:  bits,
		Bytes_per_sample: bytesPerSample,
		Num_channels:     1,
		Sample_rate:      rate,
		Flags:            wvencode.CONFIG_HIGH_FLAG,
	}
	if wvencode.WavpackSetConfiguration(wpc, cfg, uint(n)) == wvencode.FALSE {
		tmp.Close()
		return nil, fmt.Errorf("wavpack config: %s", wvencode.WavpackGetErrorMessage(wpc))
	}
	if wvencode.WavpackPackInit(wpc) == wvencode.FALSE {
		tmp.Close()
		return nil, fmt.Errorf("wavpack init: %s", wvencode.WavpackGetErrorMessage(wpc))
	}

	buf := int32ToWavPackBuffer(samples, bytesPerSample)
	const chunk = 4096
	for offset := 0; offset < n; {
		end := offset + chunk
		if end > n {
			end = n
		}
		count := uint(end - offset)
		wpc.Byte_idx = 0
		if wvencode.WavpackPackSamples(wpc, buf[offset:end], count) == wvencode.FALSE {
			tmp.Close()
			return nil, fmt.Errorf("wavpack pack: %s", wvencode.WavpackGetErrorMessage(wpc))
		}
		offset = end
	}
	if wvencode.WavpackFlushSamples(wpc) == wvencode.FALSE {
		tmp.Close()
		return nil, fmt.Errorf("wavpack flush: %s", wvencode.WavpackGetErrorMessage(wpc))
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("wavpack close: %w", err)
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("wavpack read: %w", err)
	}

	out := make([]byte, wvpHeaderSize+len(raw))
	binary.LittleEndian.PutUint32(out[wvpHeaderNumSamples:], uint32(n))
	binary.LittleEndian.PutUint32(out[wvpHeaderSampleRate:], uint32(rate))
	binary.LittleEndian.PutUint32(out[wvpHeaderBitsPerSample:], uint32(bits))
	binary.LittleEndian.PutUint32(out[wvpHeaderStreamVersion:], uint32(wvStreamVersion))
	copy(out[wvpHeaderSize:], raw)
	return out, nil
}

func decodeWavPackInt16Range(wire []byte, numSamples, start, end int) ([]int16, error) {
	raw, bits, _, err := decodeWavPackRange(wire, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	if bits != 16 {
		return nil, fmt.Errorf("wavpack: expected 16-bit payload, got %d", bits)
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

func decodeWavPackInt24Range(wire []byte, numSamples, start, end int) ([]int32, error) {
	raw, _, _, err := decodeWavPackRange(wire, numSamples, start, end)
	return raw, err
}

func decodeWavPackRange(wire []byte, numSamples, start, end int) ([]int32, int, int16, error) {
	if len(wire) < wvpHeaderSize {
		return nil, 0, 0, fmt.Errorf("wavpack payload too short: %d bytes", len(wire))
	}
	hdrSamples := int(binary.LittleEndian.Uint32(wire[wvpHeaderNumSamples:]))
	if hdrSamples != numSamples {
		return nil, 0, 0, fmt.Errorf("wavpack header sample mismatch: %d vs %d", hdrSamples, numSamples)
	}
	bits := int(binary.LittleEndian.Uint32(wire[wvpHeaderBitsPerSample:]))
	version := int16(binary.LittleEndian.Uint32(wire[wvpHeaderStreamVersion:]))
	data := wire[wvpHeaderSize:]

	all, err := wavpacknative.DecodeMonoPCM(data, version, numSamples, bits)
	if err != nil {
		return nil, 0, 0, err
	}
	if start < 0 {
		start = 0
	}
	if end > numSamples {
		end = numSamples
	}
	return all[start:end], bits, version, nil
}

func int32ToWavPackBuffer(samples []int32, bytesPerSample int) []int {
	out := make([]int, len(samples))
	for i, v := range samples {
		switch bytesPerSample {
		case 2:
			out[i] = int(int16(v))
		case 3:
			out[i] = int(v & 0xffffff)
		default:
			out[i] = int(v)
		}
	}
	return out
}
