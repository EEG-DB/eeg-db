package main

/*
#include <stdint.h>
*/
import "C"

import (
	"encoding/binary"
	"math"
	"unsafe"

	"github.com/eegdb/eegdb/pkg/common"
	"github.com/eegdb/eegdb/pkg/compress"
)

const (
	codecOK                 = 0
	codecErrInvalidArgument = 1
	codecErrDecode          = 2
	codecErrOutputTooSmall  = 3
	codecErrUnsupported     = 4
)

//export EEGDBCodecVersion
func EEGDBCodecVersion() C.uint32_t {
	return 1
}

//export EEGDBCodecDecode
func EEGDBCodecDecode(dataType C.uint8_t, algo C.uint8_t, numSamples C.int, input unsafe.Pointer, inputLen C.int, output unsafe.Pointer, outputCap C.int, outputLen *C.int) C.int {
	if numSamples < 0 || inputLen < 0 || outputCap < 0 || outputLen == nil {
		return codecErrInvalidArgument
	}
	if inputLen > 0 && input == nil {
		return codecErrInvalidArgument
	}
	if outputCap > 0 && output == nil {
		return codecErrInvalidArgument
	}
	payload := C.GoBytes(input, inputLen)
	n := int(numSamples)
	var raw []byte
	var err error

	switch uint8(dataType) {
	case common.DataTypeADC_RAW_INT16:
		var samples []int16
		if uint8(algo) == common.CompressNone {
			samples, err = decodeRawInt16(payload, n)
		} else {
			samples, err = compress.DecodeInt16SamplesRange(payload, uint8(algo), n, 0, n)
		}
		if err == nil {
			raw = encodeInt16(samples)
		}
	case common.DataTypeADC_RAW_INT24:
		var samples []int32
		if uint8(algo) == common.CompressNone {
			samples, err = decodeRawInt24(payload, n)
		} else {
			samples, err = compress.DecodeInt32SamplesRange(payload, uint8(algo), n, 0, n)
		}
		if err == nil {
			raw = encodeInt32(samples)
		}
	case common.DataTypeFLOAT32:
		var samples []float32
		if uint8(algo) == common.CompressNone {
			samples, err = decodeRawFloat32(payload, n)
		} else {
			samples, err = compress.DecodeFloat32Samples(payload, uint8(algo), n)
		}
		if err == nil {
			raw = encodeFloat32(samples)
		}
	case common.DataTypeFLOAT64:
		var samples []float64
		if uint8(algo) == common.CompressNone {
			samples, err = decodeRawFloat64(payload, n)
		} else {
			samples, err = compress.DecodeFloat64Samples(payload, uint8(algo), n)
		}
		if err == nil {
			raw = encodeFloat64(samples)
		}
	case common.DataTypeINT64:
		var samples []int64
		if uint8(algo) == common.CompressNone {
			samples, err = decodeRawInt64(payload, n)
		} else {
			samples, err = compress.DecodeInt64Samples(payload, uint8(algo), n)
		}
		if err == nil {
			raw = encodeInt64(samples)
		}
	default:
		return codecErrUnsupported
	}
	if err != nil {
		return codecErrDecode
	}
	*outputLen = C.int(len(raw))
	if len(raw) > int(outputCap) {
		return codecErrOutputTooSmall
	}
	if len(raw) > 0 {
		out := unsafe.Slice((*byte)(output), len(raw))
		copy(out, raw)
	}
	return codecOK
}

func main() {}

func decodeRawInt16(data []byte, n int) ([]int16, error) {
	if len(data) != n*2 {
		return nil, errRawSize
	}
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(data[i*2:]))
	}
	return out, nil
}

func decodeRawInt24(data []byte, n int) ([]int32, error) {
	if len(data) != n*3 {
		return nil, errRawSize
	}
	out := make([]int32, n)
	for i := range out {
		v := int32(data[i*3]) | int32(data[i*3+1])<<8 | int32(data[i*3+2])<<16
		if v&0x800000 != 0 {
			v |= ^0xffffff
		}
		out[i] = v
	}
	return out, nil
}

func decodeRawFloat32(data []byte, n int) ([]float32, error) {
	if len(data) != n*4 {
		return nil, errRawSize
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}

func decodeRawFloat64(data []byte, n int) ([]float64, error) {
	if len(data) != n*8 {
		return nil, errRawSize
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

func decodeRawInt64(data []byte, n int) ([]int64, error) {
	if len(data) != n*8 {
		return nil, errRawSize
	}
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

type rawSizeError struct{}

func (rawSizeError) Error() string { return "raw payload size mismatch" }

var errRawSize rawSizeError

func encodeInt16(samples []int16) []byte {
	out := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(v))
	}
	return out
}

func encodeInt32(samples []int32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], uint32(v))
	}
	return out
}

func encodeFloat32(samples []float32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

func encodeFloat64(samples []float64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(v))
	}
	return out
}

func encodeInt64(samples []int64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], uint64(v))
	}
	return out
}
