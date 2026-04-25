package api

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/eegdb/eegdb/pkg/api/pb"
)

func BenchmarkJSONWriteSample(b *testing.B) {
	req := map[string]interface{}{
		"timestamp": int64(1714012800000000),
		"value":     int16(1234),
	}
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(req)
		_ = buf.Bytes()
	}
}

func BenchmarkProtobufWriteSample(b *testing.B) {
	req := &pb.WriteSampleRequest{
		Timestamp: 1714012800000000,
		Value:     1234,
	}
	for i := 0; i < b.N; i++ {
		_ = pb.MarshalWriteSampleRequest(req)
	}
}

func BenchmarkJSONWriteBatch100(b *testing.B) {
	req := map[string]interface{}{
		"start_timestamp": int64(1714012800000000),
		"values":          make([]int16, 100),
	}
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(req)
		_ = buf.Bytes()
	}
}

func BenchmarkProtobufWriteBatchInt16_100(b *testing.B) {
	req := &pb.WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       pb.DataTypeADC_RAW_INT16,
		Int16Data:      make([]int16, 100),
	}
	for i := 0; i < b.N; i++ {
		_ = pb.MarshalWriteBatchRequest(req)
	}
}

func BenchmarkProtobufWriteBatchFloat32_100(b *testing.B) {
	req := &pb.WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       pb.DataTypeFLOAT32,
		FloatData:      make([]float32, 100),
	}
	for i := 0; i < b.N; i++ {
		_ = pb.MarshalWriteBatchRequest(req)
	}
}

func BenchmarkJSONWriteBatch1000(b *testing.B) {
	req := map[string]interface{}{
		"start_timestamp": int64(1714012800000000),
		"values":          make([]int16, 1000),
	}
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(req)
		_ = buf.Bytes()
	}
}

func BenchmarkProtobufWriteBatchInt16_1000(b *testing.B) {
	req := &pb.WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       pb.DataTypeADC_RAW_INT16,
		Int16Data:      make([]int16, 1000),
	}
	for i := 0; i < b.N; i++ {
		_ = pb.MarshalWriteBatchRequest(req)
	}
}

func BenchmarkProtobufWriteBatchFloat64_1000(b *testing.B) {
	req := &pb.WriteBatchRequest{
		StartTimestamp: 1714012800000000,
		DataType:       pb.DataTypeFLOAT64,
		DoubleData:     make([]float64, 1000),
	}
	for i := 0; i < b.N; i++ {
		_ = pb.MarshalWriteBatchRequest(req)
	}
}
