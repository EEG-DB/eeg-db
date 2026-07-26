package engine

import (
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
)

// TypedChannelBuffer holds a contiguous typed sample run for one channel.
type TypedChannelBuffer struct {
	DataType   uint8
	StartIndex uint64
	Int16      []int16
	Int24      []int32
	Float32    []float32
	Float64    []float64
	Int64      []int64
}

func (b *TypedChannelBuffer) count() int {
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return len(b.Int16)
	case domain.DataTypeADC_RAW_INT24:
		return len(b.Int24)
	case domain.DataTypeFLOAT32:
		return len(b.Float32)
	case domain.DataTypeFLOAT64:
		return len(b.Float64)
	case domain.DataTypeINT64:
		return len(b.Int64)
	default:
		return 0
	}
}

func (b *TypedChannelBuffer) approxBytes() int64 {
	n := b.count()
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return int64(n * 2)
	case domain.DataTypeADC_RAW_INT24:
		return int64(n * 4)
	case domain.DataTypeFLOAT32:
		return int64(n * 4)
	case domain.DataTypeFLOAT64, domain.DataTypeINT64:
		return int64(n * 8)
	default:
		return 0
	}
}

// WriteContinuous appends contiguous samples starting at startIndex.
func (b *TypedChannelBuffer) WriteContinuous(startIndex uint64, dataType uint8, data interface{}) error {
	if b.DataType == 0 {
		b.DataType = dataType
		b.StartIndex = startIndex
	} else if b.DataType != dataType {
		return fmt.Errorf("data type mismatch: have %d got %d", b.DataType, dataType)
	}

	expected := b.StartIndex + uint64(b.count())
	if startIndex != expected {
		return fmt.Errorf("non-contiguous write: expected index %d got %d", expected, startIndex)
	}

	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		v, ok := data.([]int16)
		if !ok {
			return fmt.Errorf("expected []int16")
		}
		b.Int16 = append(b.Int16, v...)
	case domain.DataTypeADC_RAW_INT24:
		v, ok := data.([]int32)
		if !ok {
			return fmt.Errorf("expected []int32")
		}
		b.Int24 = append(b.Int24, v...)
	case domain.DataTypeFLOAT32:
		v, ok := data.([]float32)
		if !ok {
			return fmt.Errorf("expected []float32")
		}
		b.Float32 = append(b.Float32, v...)
	case domain.DataTypeFLOAT64:
		v, ok := data.([]float64)
		if !ok {
			return fmt.Errorf("expected []float64")
		}
		b.Float64 = append(b.Float64, v...)
	case domain.DataTypeINT64:
		v, ok := data.([]int64)
		if !ok {
			return fmt.Errorf("expected []int64")
		}
		b.Int64 = append(b.Int64, v...)
	default:
		return fmt.Errorf("unsupported typed data type: %d", dataType)
	}
	return nil
}

func (b *TypedChannelBuffer) toColumnChunk(channelID uint16) domain.ColumnChunk {
	chunk := domain.ColumnChunk{
		ChannelID:  channelID,
		DataType:   b.DataType,
		StartIndex: b.StartIndex,
	}
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		chunk.Samples = b.Int16
	case domain.DataTypeADC_RAW_INT24:
		chunk.Samples24 = b.Int24
	case domain.DataTypeFLOAT32:
		chunk.Float32 = b.Float32
	case domain.DataTypeFLOAT64:
		chunk.Float64 = b.Float64
	case domain.DataTypeINT64:
		chunk.Int64 = b.Int64
	}
	return chunk
}

// ReadFloat32ByIndex returns float32 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadFloat32ByIndex(startIndex, endIndex uint64) []float32 {
	if b.DataType != domain.DataTypeFLOAT32 || len(b.Float32) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Float32))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Float32))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]float32, to-from)
	copy(out, b.Float32[from:to])
	return out
}

// ReadInt24ByIndex returns int24 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadInt24ByIndex(startIndex, endIndex uint64) []int32 {
	if b.DataType != domain.DataTypeADC_RAW_INT24 || len(b.Int24) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int24))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int24))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int32, to-from)
	copy(out, b.Int24[from:to])
	return out
}

// ReadFloat64ByIndex returns float64 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadFloat64ByIndex(startIndex, endIndex uint64) []float64 {
	if b.DataType != domain.DataTypeFLOAT64 || len(b.Float64) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Float64))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Float64))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]float64, to-from)
	copy(out, b.Float64[from:to])
	return out
}

// ReadInt64ByIndex returns int64 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadInt64ByIndex(startIndex, endIndex uint64) []int64 {
	if b.DataType != domain.DataTypeINT64 || len(b.Int64) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int64))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int64))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int64, to-from)
	copy(out, b.Int64[from:to])
	return out
}

// ReadInt16ByIndex returns int16 samples in range from buffer.
func (b *TypedChannelBuffer) ReadInt16ByIndex(startIndex, endIndex uint64) []int16 {
	if b.DataType != domain.DataTypeADC_RAW_INT16 || len(b.Int16) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int16))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int16))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int16, to-from)
	copy(out, b.Int16[from:to])
	return out
}
