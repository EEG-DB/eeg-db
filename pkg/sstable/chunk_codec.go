package sstable

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
)

func encodeChunkPayload(chunk common.ColumnChunk) (compressed []byte, algo uint8, numSamples uint32, uncompressedSize uint32, err error) {
	count := common.ColumnChunkCount(chunk)
	if count == 0 && chunk.DataType != common.DataTypeEVENT {
		return nil, 0, 0, 0, fmt.Errorf("empty chunk for channel %d data type %d", chunk.ChannelID, chunk.DataType)
	}

	switch chunk.DataType {
	case common.DataTypeADC_RAW_INT16:
		if len(chunk.Samples) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int16 samples for channel %d", chunk.ChannelID)
		}
		compressed, algo, err = compress.EncodeInt16Samples(chunk.Samples)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Samples))
		uncompressedSize = numSamples * 2

	case common.DataTypeADC_RAW_INT24:
		if len(chunk.Samples24) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int24 samples for channel %d", chunk.ChannelID)
		}
		if compress.IsWorthCompressingInt32(chunk.Samples24, 3) {
			compressed, algo, err = compress.EncodeInt32Samples(chunk.Samples24)
			if err != nil {
				return nil, 0, 0, 0, err
			}
		} else {
			compressed, err = encodeInt24Raw(chunk.Samples24)
			if err != nil {
				return nil, 0, 0, 0, err
			}
			algo = common.CompressNone
		}
		numSamples = uint32(len(chunk.Samples24))
		uncompressedSize = numSamples * 3

	case common.DataTypeFLOAT32:
		if len(chunk.Float32) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty float32 samples for channel %d", chunk.ChannelID)
		}
		compressed, algo, err = compress.EncodeFloat32Samples(chunk.Float32)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Float32))
		uncompressedSize = numSamples * 4

	case common.DataTypeFLOAT64:
		if len(chunk.Float64) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty float64 samples for channel %d", chunk.ChannelID)
		}
		compressed, algo, err = compress.EncodeFloat64Samples(chunk.Float64)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Float64))
		uncompressedSize = numSamples * 8

	case common.DataTypeINT64:
		if len(chunk.Int64) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int64 samples for channel %d", chunk.ChannelID)
		}
		compressed = encodeInt64Raw(chunk.Int64)
		algo = common.CompressNone
		numSamples = uint32(len(chunk.Int64))
		uncompressedSize = numSamples * 8

	case common.DataTypeEVENT:
		if len(chunk.Events) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty events for channel %d", chunk.ChannelID)
		}
		compressed, err = encodeEvents(chunk.Events)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		algo = common.CompressNone
		numSamples = uint32(len(chunk.Events))
		uncompressedSize = uint32(len(compressed))

	default:
		return nil, 0, 0, 0, fmt.Errorf("unsupported data type: %d", chunk.DataType)
	}

	return compressed, algo, numSamples, uncompressedSize, nil
}

func decodeChunkPayload(header ChunkHeader, compressed []byte) (common.ColumnChunk, error) {
	chunk := common.ColumnChunk{
		ChannelID: header.ChannelID,
		DataType:  header.DataType,
	}
	n := int(header.NumSamples)

	switch header.DataType {
	case common.DataTypeADC_RAW_INT16:
		var samples []int16
		var err error
		switch header.CompressAlgo {
		case common.CompressDeltaBitPack, common.CompressLZ4:
			samples, err = compress.DecodeInt16Samples(compressed, header.CompressAlgo, n)
		case common.CompressNone:
			samples, err = decodeInt16Raw(compressed, n)
		default:
			return chunk, fmt.Errorf("unsupported compression for int16: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples = samples

	case common.DataTypeADC_RAW_INT24:
		var samples []int32
		var err error
		switch header.CompressAlgo {
		case common.CompressDeltaBitPack, common.CompressLZ4:
			samples, err = compress.DecodeInt32Samples(compressed, header.CompressAlgo, n)
		case common.CompressNone:
			samples, err = decodeInt24Raw(compressed, n)
		default:
			return chunk, fmt.Errorf("unsupported compression for int24: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples24 = samples

	case common.DataTypeFLOAT32:
		var samples []float32
		var err error
		switch header.CompressAlgo {
		case common.CompressGorillaXOR, common.CompressLZ4:
			samples, err = compress.DecodeFloat32Samples(compressed, header.CompressAlgo, n)
		case common.CompressNone:
			samples, err = compress.DecodeFloat32Raw(compressed, n)
		default:
			return chunk, fmt.Errorf("unsupported compression for float32: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Float32 = samples

	case common.DataTypeFLOAT64:
		var samples []float64
		var err error
		switch header.CompressAlgo {
		case common.CompressGorillaXOR, common.CompressLZ4:
			samples, err = compress.DecodeFloat64Samples(compressed, header.CompressAlgo, n)
		case common.CompressNone:
			samples, err = decodeFloat64Raw(compressed, n)
		default:
			return chunk, fmt.Errorf("unsupported compression for float64: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Float64 = samples

	case common.DataTypeINT64:
		if header.CompressAlgo != common.CompressNone {
			return chunk, fmt.Errorf("unsupported compression for int64: %d", header.CompressAlgo)
		}
		samples, err := decodeInt64Raw(compressed, n)
		if err != nil {
			return chunk, err
		}
		chunk.Int64 = samples

	case common.DataTypeEVENT:
		if header.CompressAlgo != common.CompressNone {
			return chunk, fmt.Errorf("unsupported compression for events: %d", header.CompressAlgo)
		}
		events, err := decodeEvents(compressed, n)
		if err != nil {
			return chunk, err
		}
		chunk.Events = events

	default:
		return chunk, fmt.Errorf("unsupported data type: %d", header.DataType)
	}

	return chunk, nil
}

func encodeInt24Raw(samples []int32) ([]byte, error) {
	out := make([]byte, len(samples)*3)
	for i, v := range samples {
		if v < -8388608 || v > 8388607 {
			return nil, fmt.Errorf("int24 value out of range at index %d: %d", i, v)
		}
		out[i*3] = byte(v)
		out[i*3+1] = byte(v >> 8)
		out[i*3+2] = byte(v >> 16)
	}
	return out, nil
}

func decodeInt24Raw(data []byte, n int) ([]int32, error) {
	want := n * 3
	if len(data) != want {
		return nil, fmt.Errorf("int24 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]int32, n)
	for i := 0; i < n; i++ {
		v := int32(data[i*3]) | int32(data[i*3+1])<<8 | int32(data[i*3+2])<<16
		if v&0x800000 != 0 {
			v |= ^0xffffff
		}
		out[i] = v
	}
	return out, nil
}

func decodeInt16Raw(data []byte, n int) ([]int16, error) {
	want := n * 2
	if len(data) != want {
		return nil, fmt.Errorf("int16 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]int16, n)
	for i := 0; i < n; i++ {
		out[i] = int16(binary.LittleEndian.Uint16(data[i*2:]))
	}
	return out, nil
}

func encodeFloat32Raw(samples []float32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

func decodeFloat32Raw(data []byte, n int) ([]float32, error) {
	want := n * 4
	if len(data) != want {
		return nil, fmt.Errorf("float32 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}

func encodeFloat64Raw(samples []float64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(v))
	}
	return out
}

func decodeFloat64Raw(data []byte, n int) ([]float64, error) {
	want := n * 8
	if len(data) != want {
		return nil, fmt.Errorf("float64 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

func encodeInt64Raw(samples []int64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], uint64(v))
	}
	return out
}

func decodeInt64Raw(data []byte, n int) ([]int64, error) {
	want := n * 8
	if len(data) != want {
		return nil, fmt.Errorf("int64 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]int64, n)
	for i := 0; i < n; i++ {
		out[i] = int64(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

// Event wire format per event:
// onset int64 | duration int64 | channel_id uint16 | code_len uint16 | code | desc_len uint16 | desc
func encodeEvents(events []common.Event) ([]byte, error) {
	var size int
	for _, e := range events {
		size += 8 + 8 + 2 + 2 + len(e.Code) + 2 + len(e.Description)
	}
	out := make([]byte, 0, size)
	for _, e := range events {
		if len(e.Code) > math.MaxUint16 || len(e.Description) > math.MaxUint16 {
			return nil, fmt.Errorf("event string too long")
		}
		buf := make([]byte, 22+len(e.Code)+len(e.Description))
		binary.LittleEndian.PutUint64(buf[0:8], uint64(e.Onset))
		binary.LittleEndian.PutUint64(buf[8:16], uint64(e.Duration))
		binary.LittleEndian.PutUint16(buf[16:18], e.ChannelID)
		binary.LittleEndian.PutUint16(buf[18:20], uint16(len(e.Code)))
		off := 20
		copy(buf[off:], e.Code)
		off += len(e.Code)
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(len(e.Description)))
		off += 2
		copy(buf[off:], e.Description)
		out = append(out, buf...)
	}
	return out, nil
}

func decodeEvents(data []byte, n int) ([]common.Event, error) {
	events := make([]common.Event, 0, n)
	off := 0
	for i := 0; i < n; i++ {
		if off+20 > len(data) {
			return nil, fmt.Errorf("truncated event %d header", i)
		}
		e := common.Event{
			Onset:     int64(binary.LittleEndian.Uint64(data[off : off+8])),
			Duration:  int64(binary.LittleEndian.Uint64(data[off+8 : off+16])),
			ChannelID: binary.LittleEndian.Uint16(data[off+16 : off+18]),
		}
		codeLen := int(binary.LittleEndian.Uint16(data[off+18 : off+20]))
		off += 20
		if off+codeLen > len(data) {
			return nil, fmt.Errorf("truncated event %d code", i)
		}
		e.Code = string(data[off : off+codeLen])
		off += codeLen
		if off+2 > len(data) {
			return nil, fmt.Errorf("truncated event %d desc len", i)
		}
		descLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2
		if off+descLen > len(data) {
			return nil, fmt.Errorf("truncated event %d desc", i)
		}
		e.Description = string(data[off : off+descLen])
		off += descLen
		events = append(events, e)
	}
	if off != len(data) {
		return nil, fmt.Errorf("trailing event bytes: %d", len(data)-off)
	}
	return events, nil
}
