package httpapi

import (
	"encoding/binary"
	"fmt"
	"math"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	protocolv1 "github.com/EEG-DB/eeg-db/proto/gen/go/eegdb/v1"
)

func decodeHTTPProtobufSamples(request *protocolv1.WriteBatchRequest) (uint8, any, error) {
	if request.GetSampleCount() == 0 {
		return 0, nil, fmt.Errorf("sample_count must be positive")
	}
	width := map[protocolv1.DataType]int{
		protocolv1.DataType_DATA_TYPE_INT16:   2,
		protocolv1.DataType_DATA_TYPE_INT24:   4,
		protocolv1.DataType_DATA_TYPE_FLOAT32: 4,
		protocolv1.DataType_DATA_TYPE_FLOAT64: 8,
		protocolv1.DataType_DATA_TYPE_INT64:   8,
	}[request.GetDataType()]
	if width == 0 {
		return 0, nil, fmt.Errorf("unsupported data type %s", request.GetDataType())
	}
	raw := request.GetSamplesLe()
	expected := uint64(request.GetSampleCount()) * uint64(width)
	if uint64(len(raw)) != expected {
		return 0, nil, fmt.Errorf("samples_le size mismatch: got %d want %d", len(raw), expected)
	}
	count := int(request.GetSampleCount())
	switch request.GetDataType() {
	case protocolv1.DataType_DATA_TYPE_INT16:
		values := make([]int16, count)
		for i := range values {
			values[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
		}
		return domain.DataTypeADC_RAW_INT16, values, nil
	case protocolv1.DataType_DATA_TYPE_INT24:
		values := make([]int32, count)
		for i := range values {
			values[i] = int32(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		return domain.DataTypeADC_RAW_INT24, values, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT32:
		values := make([]float32, count)
		for i := range values {
			values[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		return domain.DataTypeFLOAT32, values, nil
	case protocolv1.DataType_DATA_TYPE_FLOAT64:
		values := make([]float64, count)
		for i := range values {
			values[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8:]))
		}
		return domain.DataTypeFLOAT64, values, nil
	case protocolv1.DataType_DATA_TYPE_INT64:
		values := make([]int64, count)
		for i := range values {
			values[i] = int64(binary.LittleEndian.Uint64(raw[i*8:]))
		}
		return domain.DataTypeINT64, values, nil
	default:
		return 0, nil, fmt.Errorf("unsupported data type %s", request.GetDataType())
	}
}
